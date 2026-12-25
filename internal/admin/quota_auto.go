package admin

import (
	"cmp"
	"context"
	"math"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/quota"
	"github.com/tekinaltun/llm-router/internal/router"
)

const tokenPlanLogin = "bl auth login --console"

var regionRe = regexp.MustCompile(`^[a-z0-9-]+$`)

// tokenPlanLoginHint: cn- dışındaki bölgeler uluslararası konsola OAuth ile
// giriş ister (yeni bl tarayıcı girişinde --console-region kabul etmez).
// Kullanım çağrısı --config vermediğinden (varsayılan profil) ipucu da vermez.
func tokenPlanLoginHint(p config.Provider) string {
	u, err := url.Parse(p.BaseURL)
	if err != nil {
		return tokenPlanLogin
	}
	// token-plan.<bölge>.maas.aliyuncs.com
	host := strings.Split(strings.ToLower(u.Hostname()), ".")
	if len(host) != 5 || !regionRe.MatchString(host[1]) || strings.HasPrefix(host[1], "cn-") {
		return tokenPlanLogin
	}
	return "bl auth login --oauth --console-site international"
}

// registerQuotaSources, yerleşik bağdaştırıcısı olmayan iki kaynağı kota yöneticisine takar.
func (s *Server) registerQuotaSources() {
	s.App.Quota.Register(func(p config.Provider) bool { return p.Kind == "claudecode" }, claudeSource(fetchClaudeQuota))
	s.App.Quota.Register(isTokenPlan, tokenPlanSource)
}

// claudeSource, Claude aboneliğinin pencerelerini kota anlık görüntüsüne çevirir.
func claudeSource(fetch func(force bool) claudeQuota) quota.Fetcher {
	return func(context.Context, config.Provider) quota.Snapshot {
		q := fetch(true)
		if !q.OK {
			status := quota.StatusError
			if q.Login {
				status = quota.StatusLogin
			}
			return quota.Snapshot{Status: status, Note: q.Error}
		}
		out := quota.Snapshot{Status: quota.StatusOK}
		for _, c := range q.Windows {
			pct := c.Utilization
			w := quota.Window{Key: c.Key, Scope: quota.ScopeAll, UsedPercent: &pct, Unit: "percent"}
			switch c.Key {
			case "seven_day":
				w.Key = "week"
			case "seven_day_opus", "seven_day_sonnet":
				// Yalnız tek modeli sınırlar; sınıfın tamamını elemez.
				w.Key, w.Info = "week_"+strings.TrimPrefix(c.Key, "seven_day_"), true
			}
			if t, err := time.Parse(time.RFC3339, c.ResetsAt); err == nil {
				w.ResetsAt = &t
			}
			out.Windows = append(out.Windows, w)
		}
		return out
	}
}

func isTokenPlan(p config.Provider) bool {
	u, err := url.Parse(p.BaseURL)
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return strings.HasPrefix(h, "token-plan") && strings.HasSuffix(h, ".maas.aliyuncs.com")
}

// tokenPlanSource, `bl usage token-plan` çıktısındaki pencereleri okur.
func tokenPlanSource(_ context.Context, p config.Provider) quota.Snapshot {
	q := fetchBailianQuota(true)
	switch q.State {
	case "missing", "login":
		return quota.Snapshot{Status: quota.StatusLogin, Note: q.Error + ": " + tokenPlanLoginHint(p)}
	case "error":
		return quota.Snapshot{Status: quota.StatusError, Note: q.Error}
	}
	out := quota.Snapshot{Status: quota.StatusOK, Windows: q.TokenPlan}
	if len(out.Windows) == 0 {
		out.Note = "Token Plan kota bilgisi okunamadı"
	}
	return out
}

var tokenPlanRe = regexp.MustCompile(`^per(\d+)(Hour|Day|Week|Month)(Percentage|ResetTime)$`)

// tokenPlanWindows, per<N><Birim>Percentage (0-1 arası kullanılan oran) ve
// ResetTime alanlarını okur. Tanınmayan ya da çelişen biçimde hiç pencere dönmez.
func tokenPlanWindows(raw any) []quota.Window {
	pct, reset := map[string]float64{}, map[string]float64{}
	var order []string
	ok := true
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case []any:
			for _, e := range x {
				walk(e)
			}
		case map[string]any:
			if x["hasQuotaData"] == false {
				ok = false
			}
			for k, val := range x {
				m := tokenPlanRe.FindStringSubmatch(k)
				n, isNum := val.(float64)
				if m == nil || !isNum {
					walk(val)
					continue
				}
				key, into := m[1]+m[2], reset
				if m[3] == "Percentage" {
					into = pct
				}
				if old, seen := into[key]; seen && old != n {
					ok = false
				} else if !seen && m[3] == "Percentage" {
					order = append(order, key)
				}
				into[key] = n
			}
		}
	}
	walk(raw)
	if !ok {
		return nil
	}
	names := map[string]string{"5Hour": "five_hour", "1Day": "day", "1Week": "week", "1Month": "month"}
	var out []quota.Window
	for _, key := range order {
		used := pct[key]
		// Aralık dışı tek değer bile ölçeğin 0-1 olmadığını gösterir: o zaman
		// yandaki "1" de %1 olabilir; hiçbirine güvenilmez.
		if used < 0 || used > 1 {
			return nil
		}
		used *= 100
		w := quota.Window{Key: names[key], Scope: quota.ScopeAll, UsedPercent: &used, Unit: "percent"}
		if w.Key == "" {
			w.Key = "per" + strings.ToLower(key)
		}
		// Zaman damgası saniye ya da milisaniye olabilir.
		if ts := reset[key]; ts >= 1e9 && !math.IsInf(ts, 0) {
			if ts < 1e12 {
				ts *= 1000
			}
			t := time.UnixMilli(int64(ts)).UTC()
			w.ResetsAt = &t
		}
		out = append(out, w)
	}
	// Map gezintisinin rastgele sırası sabitlenir (kısa pencere önce).
	rank := map[string]int{"five_hour": 1, "day": 2, "week": 3, "month": 4}
	slices.SortFunc(out, func(a, b quota.Window) int {
		return cmp.Or(cmp.Compare(rank[a.Key], rank[b.Key]), cmp.Compare(a.Key, b.Key))
	})
	return out
}

// --- döngü ve tetikleme ---

// StartQuota, düzenli kota sorgusunu başlatır; ctx bitince durur. Yalnız gerçek
// sunucu çağırır: çağrılmadıysa refreshQuota da etkisizdir.
func (s *Server) StartQuota(ctx context.Context) {
	s.mu.Lock()
	s.quotaCtx = ctx
	s.mu.Unlock()
	go s.App.Quota.Run(ctx)
}

// refreshQuota, anahtar ya da sağlayıcı değişince (kayıttan sonra) çağrılır:
// eski sonuç yetersiz sayılır; isteği bekletmeyen sorgu yalnız döngü çalışıyorsa
// ve aralık açıksa yapılır (0 iken yalnız yenile düğmesi sorar).
func (s *Server) refreshQuota() {
	s.App.Quota.Invalidate()
	s.mu.Lock()
	ctx := s.quotaCtx
	s.mu.Unlock()
	if ctx != nil && s.App.Quota.Interval() > 0 {
		go s.App.Quota.Refresh(ctx)
	}
}

// providersWoken: yeni açılan ya da etkinken düzenlenen sağlayıcı var mı.
func providersWoken(prev, next []config.Provider) bool {
	old := map[string]config.Provider{}
	for _, p := range prev {
		old[p.ID] = p
	}
	for _, p := range next {
		if was, ok := old[p.ID]; p.Enabled && (!ok || !reflect.DeepEqual(was, p)) {
			return true
		}
	}
	return false
}

// --- yönetim API'si ---

type quotaProvider struct {
	ID          string                 `json:"id"`
	Name        string                 `json:"name"`
	Billing     string                 `json:"billing"`
	Status      string                 `json:"status"`
	Note        string                 `json:"note"`
	Source      string                 `json:"source"` // api | measured
	FetchedAt   string                 `json:"fetched_at"`
	States      map[string]quota.State `json:"states"`
	Windows     []quota.Window         `json:"windows"`
	FreeModels  *int                   `json:"free_models"`
	RequestsDay int64                  `json:"requests_day"`
	TokensDay   int64                  `json:"tokens_day"`
}

func rfc3339(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// quotaProviders, etkin her sağlayıcı için otomatik kota durumunu toplar.
func (s *Server) quotaProviders() []quotaProvider {
	m, cfg := s.App.Quota, s.App.Config()
	out := []quotaProvider{}
	for _, p := range cfg.Providers {
		if !p.Enabled {
			continue
		}
		u := s.App.Limits.ProviderUsage(p.ID)
		q := quotaProvider{ID: p.ID, Name: p.Name, Billing: p.Billing, Status: quota.StatusUnsupported, Source: "measured",
			States: map[string]quota.State{}, Windows: []quota.Window{}, RequestsDay: u.RequestsDay, TokensDay: u.TokensDay}
		// Yalnız sağlayıcının açık modellerinde gerçekten bulunan sınıflar.
		for _, mod := range cfg.Models {
			if mod.ProviderID != p.ID || !mod.Enabled || mod.AutoDisabled {
				continue
			}
			if class := s.App.Engine.Class(mod, p); class != router.ClassLocal {
				q.States[class], _ = m.State(p.ID, class)
			}
		}
		if snap, ok := m.Snapshot(p.ID); ok {
			q.Status, q.Note, q.FetchedAt = snap.Status, snap.Note, rfc3339(snap.FetchedAt)
			if snap.Status != quota.StatusUnsupported {
				q.Source = "api"
			}
			q.Windows = append(q.Windows, snap.Windows...)
			// Liste yöneticide olduğu gibi 24 saat geçerli sayılır.
			if snap.FreeModels != nil && time.Since(snap.FreeAt) <= 24*time.Hour {
				n := len(snap.FreeModels)
				q.FreeModels = &n
			}
		} else if m.Supports(p) {
			q.Status, q.Source = "pending", "api"
		}
		out = append(out, q)
	}
	return out
}

func (s *Server) putQuotaSettings(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var body struct {
		Interval *int `json:"interval_minutes"`
	}
	if err := decode(r, &body); err != nil || body.Interval == nil {
		WriteJSON(w, 400, map[string]any{"error": "interval_minutes required"})
		return
	}
	if err := s.App.Quota.SetInterval(*body.Interval); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	s.App.Store.Audit("admin", "quota_interval", "minutes="+strconv.Itoa(*body.Interval))
	WriteJSON(w, 200, map[string]any{"ok": true})
}
