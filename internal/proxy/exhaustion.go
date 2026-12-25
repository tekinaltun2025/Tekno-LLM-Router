package proxy

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // Windows'ta saat dilimi verisi yok: Google günlük kotası Los Angeles gece yarısında sıfırlanır

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
)

// exhaustion, sağlayıcının "kota/bakiye/hız sınırı bitti" cevabının özetidir.
type exhaustion struct {
	account bool      // hesap geneli mi (değilse yalnız bu model)
	until   time.Time // sıfır = sağlayıcı süre bildirmedi
	exact   bool      // until mesajdaki açık sıfırlanma zamanından geldi
	kind    string    // "quota" | "balance" | "rate"
}

const (
	maxParkBackoff = 6 * time.Hour
	// maxFailureCooldown, sıradan arıza ve hız sınırı beklemesinin üst sınırı.
	maxFailureCooldown = 15 * time.Minute
	// maxResetAhead, inanılacak en uzak sıfırlanma zamanı (aylık kota + pay).
	maxResetAhead = 32 * 24 * time.Hour
)

var (
	requestSizeRe    = regexp.MustCompile(`(?i)too large|reduce the length|context length|maximum context`)
	accountQuotaRe   = regexp.MustCompile(`(?i)token-plan|free-models-per-day`)
	accountRateRe    = regexp.MustCompile(`(?i)free-models-per-|free models? per[- ]min`)
	accountBalanceRe = regexp.MustCompile(`(?i)insufficient (credits?|balance|funds?)|credit balance|out of credits|purchase more credits`)
	modelLimitRe     = regexp.MustCompile(`(?i)(quota|rate limit)[^.]{0,80}(exceeded|exhausted|reached)|exceeded your current quota`)

	resetWordRe = regexp.MustCompile(`(?i)reset`)
	resetFullRe = regexp.MustCompile(`(\d{4}-\d{2}-\d{2})[ T](\d{2}:\d{2})(:\d{2})?(?:\.\d+)?(?: ?([+-]\d{2}:?\d{2})\b)?`)
	resetDayRe  = regexp.MustCompile(`(?:^|[^\d-])(\d{2}-\d{2} \d{2}:\d{2}:\d{2}) UTC`)
	retryInRe   = regexp.MustCompile(`(?i)(?:retry|try again) in `)
	durPartRe   = regexp.MustCompile(`^[\s,]*(?:and\s+)?(\d+(?:\.\d+)?)\s*([a-z]+)`)
)

var durUnits = map[string]time.Duration{
	"ms": time.Millisecond,
	"s":  time.Second, "sec": time.Second, "secs": time.Second, "second": time.Second, "seconds": time.Second,
	"m": time.Minute, "min": time.Minute, "mins": time.Minute, "minute": time.Minute, "minutes": time.Minute,
	"h": time.Hour, "hr": time.Hour, "hrs": time.Hour, "hour": time.Hour, "hours": time.Hour,
	"d": 24 * time.Hour, "day": 24 * time.Hour, "days": 24 * time.Hour,
}

// classifyExhaustion, başarısız yanıtın kota/bakiye tükenmesi olup olmadığını söyler.
func classifyExhaustion(status int, h http.Header, msg string, now time.Time) (exhaustion, bool) {
	var ex exhaustion
	if requestSizeRe.MatchString(msg) {
		return ex, false // istek çok büyük; bekletmek işe yaramaz
	}
	switch {
	case accountQuotaRe.MatchString(msg):
		ex.account, ex.kind = true, "quota"
	case accountRateRe.MatchString(msg):
		ex.account, ex.kind = true, "rate" // dakikalık ücretsiz sınır: kısa sürer
	case status == http.StatusPaymentRequired || accountBalanceRe.MatchString(msg):
		ex.account, ex.kind = true, "balance"
	case status == http.StatusTooManyRequests || modelLimitRe.MatchString(msg):
		ex.kind = "rate"
		if strings.Contains(strings.ToLower(msg), "quota") {
			ex.kind = "quota"
		}
	default:
		return ex, false
	}
	if t, ok := resetTime(msg, now); ok {
		ex.until, ex.exact = t, true
	} else if d, ok := retryDelay(h, msg, now); ok {
		ex.until = now.Add(d)
	}
	return ex, true
}

// applyGoogle, Google'ın google.rpc.QuotaFailure ayrıntısı varsa beklemeyi ona göre
// düzeltir: günlük sınır Pasifik saatiyle gece yarısı, dakikalık sınır retryDelay kadar
// sonra açılır. Gövde nesne, tek öğeli dizi ya da SSE olayı olabilir.
func (ex *exhaustion) applyGoogle(body []byte, now time.Time) {
	at := bytes.IndexByte(body, '{')
	if at < 0 {
		return
	}
	var b struct {
		Error struct {
			Details []struct {
				Type       string `json:"@type"`
				Violations []struct {
					QuotaID string `json:"quotaId"`
				} `json:"violations"`
				RetryDelay string `json:"retryDelay"`
			} `json:"details"`
		} `json:"error"`
	}
	if json.NewDecoder(bytes.NewReader(body[at:])).Decode(&b) != nil {
		return
	}
	var day, minute bool
	var delay time.Duration
	for _, d := range b.Error.Details {
		switch {
		case strings.HasSuffix(d.Type, "google.rpc.QuotaFailure"):
			for _, v := range d.Violations {
				day = day || strings.Contains(v.QuotaID, "PerDay")
				minute = minute || strings.Contains(v.QuotaID, "PerMinute")
			}
		case strings.HasSuffix(d.Type, "google.rpc.RetryInfo"):
			delay, _ = time.ParseDuration(d.RetryDelay)
		}
	}
	switch {
	case day: // retryDelay burada da gelir ama günlük sınırı açmaz
		ex.kind, ex.until, ex.exact = "quota", pacificMidnight(now), true
	case minute:
		ex.kind = "rate"
		if delay > 0 && delay <= maxFailureCooldown {
			ex.until, ex.exact = now.Add(delay), true
		}
	}
}

// pacificMidnight, now'dan sonraki ilk Los Angeles gece yarısıdır.
func pacificMidnight(now time.Time) time.Time {
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		loc = time.FixedZone("PST", -8*3600) // saat dilimi verisi yok (Windows): yazın en çok 1 saat geç
	}
	y, m, d := now.In(loc).Date()
	return time.Date(y, m, d+1, 0, 0, 0, 0, loc)
}

// resetTime, "reset" sözcüğünden sonraki açık zamanı okur; saat farkı (+03:00)
// yazılmamışsa UTC sayılır. Geçmişteki ve 32 günden uzak zamanlar yok sayılır.
func resetTime(msg string, now time.Time) (time.Time, bool) {
	at := resetWordRe.FindStringIndex(msg)
	if at == nil {
		return time.Time{}, false
	}
	rest, now := msg[at[1]:], now.UTC()
	var t time.Time
	var err error
	if m := resetFullRe.FindStringSubmatch(rest); m != nil {
		sec := m[3]
		if sec == "" {
			sec = ":00"
		}
		zone := strings.ReplaceAll(m[4], ":", "")
		if zone == "" {
			zone = "+0000"
		}
		t, err = time.Parse(time.DateTime+"-0700", m[1]+" "+m[2]+sec+zone)
	} else if m := resetDayRe.FindStringSubmatch(rest); m != nil {
		t, err = time.Parse(time.DateTime, strconv.Itoa(now.Year())+"-"+m[1])
		if err == nil && now.Sub(t) > 24*time.Hour {
			t = t.AddDate(1, 0, 0)
		}
	} else {
		return time.Time{}, false
	}
	return t, err == nil && t.After(now) && t.Sub(now) <= maxResetAhead
}

// retryDelay, mesajdaki "retry in 34.2s" süresini, yoksa Retry-After başlığını okur.
func retryDelay(h http.Header, msg string, now time.Time) (time.Duration, bool) {
	var d time.Duration
	if at := retryInRe.FindStringIndex(msg); at != nil {
		d = wordDuration(msg[at[1]:])
	}
	if d > 0 {
		// mesajdaki süre başlığı yener
	} else if v := strings.TrimSpace(h.Get("Retry-After")); v != "" {
		if t, err := http.ParseTime(v); err == nil {
			d = t.Sub(now)
		} else {
			d, _ = time.ParseDuration(v + "s")
		}
	}
	return d, d > 0 && d <= maxResetAhead
}

// wordDuration, metnin başındaki süreyi okur: "34.2s", "7m12.5s", "5 minutes",
// "1 hour and 30 min". Tanınmayan birimde durur; süre yoksa 0 döner.
func wordDuration(s string) time.Duration {
	s = strings.ToLower(s)
	var sum float64
	for {
		m := durPartRe.FindStringSubmatch(s)
		if m == nil || durUnits[m[2]] == 0 {
			break
		}
		n, _ := strconv.ParseFloat(m[1], 64)
		sum += n * float64(durUnits[m[2]])
		s = s[len(m[0]):]
	}
	return time.Duration(math.Round(min(sum, float64(2*maxResetAhead))))
}

// markBodyError, HTTP 200 ile gelen hatayı tükenme ya da sıradan arıza olarak işaretler.
func (p *Proxy) markBodyError(cfg *config.Config, m core.Model, resp *http.Response, class, msg string, body []byte) {
	if ex, ok := classifyExhaustion(resp.StatusCode, resp.Header, msg, time.Now()); ok {
		ex.applyGoogle(body, time.Now())
		p.markExhausted(cfg, m, ex, msg)
		return
	}
	p.markFailure(m.ID, class, msg)
}

// markExhausted, tükenen modeli sıfırlanma zamanına kadar bekletir. Hesap geneli
// tükenmede aynı sağlayıcının aynı maliyet sınıfındaki (router.Engine.Class) açık
// modelleri de birlikte bekletilir.
func (p *Proxy) markExhausted(cfg *config.Config, m core.Model, ex exhaustion, msg string) {
	now := time.Now()
	failures, cur, last, _ := p.App.Store.Health(m.ID)
	if !cur.After(now) || !isParkError(last) {
		failures++ // tükenme yüzünden zaten bekleyen modele gelen eşzamanlı hatalar süreyi katlamaz
	}
	failures = max(failures, 3)
	limit := maxParkBackoff
	if ex.kind == "rate" {
		limit = maxFailureCooldown
	}
	backoff := failureBackoff(failures, limit)
	if ex.account && ex.kind != "rate" && ex.until.IsZero() {
		backoff = max(backoff, time.Hour)
	}
	until := now.Add(backoff)
	if ex.exact || ex.until.After(until) {
		until = ex.until
	}
	ids := []string{m.ID}
	if prov, ok := cfg.Provider(m.ProviderID); ok && ex.account {
		class := p.App.Engine.Class(m, prov)
		for _, o := range cfg.Models {
			if o.ID != m.ID && o.Enabled && o.ProviderID == m.ProviderID && p.App.Engine.Class(o, prov) == class {
				ids = append(ids, o.ID)
			}
		}
	}
	for _, id := range ids {
		until := until
		if _, cur, last, _ := p.App.Store.Health(id); cur.After(now) {
			// Süren tükenme beklemesini yalnız sağlayıcının bildirdiği daha geç sıfırlanma
			// zamanı uzatır; sıradan arıza beklemesinin yerini tükenme alır (geç olan geçerli).
			if isParkError(last) && !(ex.exact && until.After(cur)) {
				continue
			}
			if cur.After(until) {
				until = cur
			}
		}
		p.App.Store.SetHealth(id, failures, until, ex.kind+": "+msg)
		p.App.Bus.Publish("health", map[string]any{"model": id, "failures": failures, "until": until})
	}
}

// isParkError, sağlık kaydındaki son hatanın markExhausted'dan geldiğini söyler.
func isParkError(last string) bool {
	kind, _, _ := strings.Cut(last, ": ")
	return kind == "quota" || kind == "balance" || kind == "rate"
}

// failureBackoff, 3. hatadan başlayıp ikiye katlanan, limit ile sınırlı beklemedir.
// Üs sınırlanır: yüzlerce ardışık hatada kaydırma taşardı.
func failureBackoff(failures int, limit time.Duration) time.Duration {
	return min(time.Minute<<min(failures-3, 10), limit)
}
