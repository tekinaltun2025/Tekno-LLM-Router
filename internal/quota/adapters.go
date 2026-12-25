package quota

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
)

// Yerleşik bağdaştırıcılar. Adresler sabittir; yapılandırmadaki adres yalnız
// sağlayıcıyı tanımaya yarar. Eksik alan hiçbir zaman sıfır sayılmaz.

const (
	bodyLimit = 1 << 20
	// Herkese açık model listeleri 1 MiB sınırına dayanıyor (OpenRouter ~960 KB).
	listLimit = 4 << 20

	noteNoKey = "API anahtarı yok"
)

var errShape = errors.New("yanıt tanınmadı")

// codeError, HTTP durumu ya da gövdedeki hata kodudur.
type codeError int

func (e codeError) Error() string { return fmt.Sprintf("hata kodu %d", int(e)) }

func isAuth(err error) bool {
	var c codeError
	return errors.As(err, &c) && (c == http.StatusUnauthorized || c == http.StatusForbidden)
}

type adapter struct {
	// quota: pencereler ve isteğe bağlı kullanıcı notu.
	quota func(m *Manager, ctx context.Context, p config.Provider, key string) ([]Window, string, error)
	// free: ücretsiz model kimlikleri; nil = liste alınamadı.
	free func(m *Manager, ctx context.Context, key string) []string
}

func (m *Manager) builtin(p config.Provider) Fetcher {
	u, err := url.Parse(p.BaseURL)
	if err != nil {
		return nil
	}
	var a adapter
	switch strings.ToLower(u.Hostname()) {
	case "openrouter.ai":
		a = adapter{openRouterQuota, openRouterFree}
	case "api.kilo.ai", "ai-gateway.kilo.ai":
		a = adapter{kiloQuota, kiloFree}
	case "api.tokenrouter.com", "www.tokenrouter.com":
		a = adapter{tokenRouterQuota, tokenRouterFree}
	case "api.commandcode.ai":
		a = adapter{commandCodeQuota, commandCodeFree}
	case "api.z.ai":
		a = adapter{zaiQuota, zaiFree}
	default:
		return nil
	}
	return func(ctx context.Context, p config.Provider) Snapshot {
		key, err := m.secret(p)
		key = strings.TrimSpace(key)
		if err != nil {
			key = ""
		}
		s := Snapshot{Status: StatusOK, FreeModels: a.free(m, ctx, key)}
		if key == "" {
			s.Status, s.Note = StatusLogin, noteNoKey
			return s
		}
		s.Windows, s.Note, err = a.quota(m, ctx, p, key)
		if err != nil {
			s.Status, s.Note = StatusError, "kota sorgulanamadı: "+err.Error()
			if isAuth(err) {
				s.Status = StatusLogin
			}
		}
		return s
	}
}

// get, adresi okuyup JSON'u out'a açar. auth boşsa Authorization gönderilmez.
// Yönlendirmeler guard.SafeClient tarafından reddedilir.
func (m *Manager) get(ctx context.Context, address, auth string, limit int64, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Accept-Language", "en-US,en")
	req.Header.Set("User-Agent", "llm-router")
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	resp, err := m.Client.Do(req)
	if err != nil {
		msg := err.Error()
		if key := strings.TrimPrefix(auth, "Bearer "); key != "" {
			msg = strings.ReplaceAll(msg, key, "***")
		}
		return errors.New(msg)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return codeError(resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(b)) > limit || json.Unmarshal(b, out) != nil {
		return errShape
	}
	return nil
}

// modelIDs, {"data":[{"id":..}]} listesinden ":free" ile bitenleri döndürür.
func (m *Manager) modelIDs(ctx context.Context, address, auth string) []string {
	var r struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if m.get(ctx, address, auth, listLimit, &r) != nil || len(r.Data) == 0 {
		return nil
	}
	out := []string{}
	for _, d := range r.Data {
		if strings.HasSuffix(d.ID, ":free") {
			out = append(out, d.ID)
		}
	}
	return out
}

// --- OpenRouter ---

func openRouterQuota(m *Manager, ctx context.Context, _ config.Provider, key string) ([]Window, string, error) {
	var k struct {
		Data *struct {
			Limit          *float64 `json:"limit"`
			LimitRemaining *float64 `json:"limit_remaining"`
			LimitReset     any      `json:"limit_reset"`
			FreeDaily      *struct {
				Used      *float64 `json:"used"`
				Limit     *float64 `json:"limit"`
				Remaining *float64 `json:"remaining"`
			} `json:"free_model_daily_requests"`
		} `json:"data"`
	}
	if err := m.get(ctx, "https://openrouter.ai/api/v1/key", "Bearer "+key, bodyLimit, &k); err != nil {
		return nil, "", err
	}
	if k.Data == nil {
		return nil, "", errShape
	}
	var out []Window
	if d := k.Data.FreeDaily; d != nil && d.Remaining != nil {
		midnight := m.now().UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
		out = append(out, Window{Key: "free_day", Scope: ScopeFree, Used: d.Used, Limit: d.Limit,
			Remaining: d.Remaining, Unit: "requests", ResetsAt: &midnight})
	}
	if rem := k.Data.LimitRemaining; rem != nil {
		w := Window{Key: "balance", Scope: ScopeAll, Limit: k.Data.Limit, Remaining: rem, Unit: "usd"}
		switch k.Data.LimitReset {
		case "daily":
			w.Key = "day"
		case "weekly":
			w.Key = "week"
		case "monthly":
			w.Key = "month"
		}
		out = append(out, w)
	}
	// Hesap bakiyesi: her anahtar göremez (403 olağan), hata yutulur.
	var c struct {
		Data struct {
			Total *float64 `json:"total_credits"`
			Usage *float64 `json:"total_usage"`
		} `json:"data"`
	}
	if m.get(ctx, "https://openrouter.ai/api/v1/credits", "Bearer "+key, bodyLimit, &c) == nil &&
		c.Data.Total != nil && c.Data.Usage != nil {
		rem := *c.Data.Total - *c.Data.Usage
		out = append(out, Window{Key: "balance", Scope: ScopeAll, Used: c.Data.Usage, Remaining: &rem, Unit: "usd"})
	}
	return out, "", nil
}

func openRouterFree(m *Manager, ctx context.Context, _ string) []string {
	ids := m.modelIDs(ctx, "https://openrouter.ai/api/v1/models", "")
	if ids == nil {
		return nil
	}
	return append(ids, "openrouter/free")
}

// --- Kilo ---

func kiloQuota(m *Manager, ctx context.Context, _ config.Provider, key string) ([]Window, string, error) {
	var r struct {
		Balance  *float64 `json:"balance"`
		Depleted bool     `json:"isDepleted"`
	}
	if err := m.get(ctx, "https://api.kilo.ai/api/profile/balance", "Bearer "+key, bodyLimit, &r); err != nil {
		return nil, "", err
	}
	if r.Balance == nil {
		return nil, "", errShape
	}
	w := Window{Key: "balance", Scope: ScopeAll, Remaining: r.Balance, Unit: "usd"}
	if r.Depleted {
		full := 100.0
		w.UsedPercent = &full
	}
	return []Window{w}, "", nil
}

func kiloFree(m *Manager, ctx context.Context, _ string) []string {
	var r struct {
		Data []struct {
			ID     string `json:"id"`
			IsFree *bool  `json:"isFree"`
		} `json:"data"`
	}
	if m.get(ctx, "https://ai-gateway.kilo.ai/api/v1/models", "", listLimit, &r) != nil {
		return nil
	}
	var out []string // isFree hiç yoksa nil kalır: biçim değişmiş
	for _, d := range r.Data {
		if d.IsFree == nil {
			continue
		}
		if out == nil {
			out = []string{}
		}
		if *d.IsFree {
			out = append(out, d.ID)
		}
	}
	return out
}

// --- TokenRouter (new-api tabanlı) ---

const tokenRouterUnitsPerUSD = 500000

func tokenRouterQuota(m *Manager, ctx context.Context, _ config.Provider, key string) ([]Window, string, error) {
	var r struct {
		Success *bool `json:"success"`
		Code    any   `json:"code"`
		Data    *struct {
			Used      *float64 `json:"total_used"`
			Available *float64 `json:"total_available"`
			Unlimited *bool    `json:"unlimited_quota"`
		} `json:"data"`
	}
	if err := m.get(ctx, "https://api.tokenrouter.com/api/usage/token/", "Bearer "+key, bodyLimit, &r); err != nil {
		return nil, "", err
	}
	d := r.Data
	if r.Success != nil && !*r.Success || r.Code == false || d == nil || d.Unlimited == nil {
		return nil, "", errShape
	}
	if *d.Unlimited {
		return nil, "anahtar sınırsız; hesap bakiyesi bu anahtarla görülemiyor", nil
	}
	if d.Available == nil {
		return nil, "", errShape
	}
	rem := *d.Available / tokenRouterUnitsPerUSD
	w := Window{Key: "balance", Scope: ScopeAll, Remaining: &rem, Unit: "usd"}
	if d.Used != nil {
		used := *d.Used / tokenRouterUnitsPerUSD
		w.Used = &used
	}
	return []Window{w}, "", nil
}

func tokenRouterFree(m *Manager, ctx context.Context, _ string) []string {
	var r struct {
		Data []struct {
			Name  string   `json:"model_name"`
			Ratio *float64 `json:"model_ratio"`
			Price *float64 `json:"model_price"`
		} `json:"data"`
	}
	if m.get(ctx, "https://api.tokenrouter.com/api/pricing", "", listLimit, &r) != nil {
		return nil
	}
	var out []string
	for _, d := range r.Data {
		if d.Ratio == nil || d.Price == nil {
			continue
		}
		if out == nil {
			out = []string{}
		}
		if *d.Ratio == 0 && *d.Price == 0 {
			out = append(out, d.Name)
		}
	}
	return out
}

// --- Command Code ---

type ccWindow struct {
	Used    *float64 `json:"used"`
	Cap     *float64 `json:"cap"`
	ResetAt any      `json:"resetAt"` // epoch ms; 0 = açık pencere yok
}

type ccLimits struct {
	FiveHour *ccWindow `json:"fiveHour"`
	Weekly   *ccWindow `json:"weekly"`
}

type ccCredits struct {
	Monthly   *float64  `json:"monthlyCredits"`
	Purchased *float64  `json:"purchasedCredits"`
	Free      *float64  `json:"freeCredits"`
	Limits    *ccLimits `json:"windowLimits"`
}

type ccShape struct {
	Credits *ccCredits `json:"credits"`
	Limits  *ccLimits  `json:"windowLimits"`
}

func (s ccShape) windows() []Window {
	var out []Window
	limits, blocking := s.Limits, false
	if c := s.Credits; c != nil {
		if limits == nil {
			limits = c.Limits
		}
		// Pencereler yalnız satın alınan kredinin olmadığı bilinirken ve ücretsiz
		// kredi yokken engeller.
		blocking = c.Purchased != nil && *c.Purchased <= 0 && (c.Free == nil || *c.Free <= 0)
		if c.Monthly != nil && c.Purchased != nil {
			rem := *c.Monthly + *c.Purchased
			if c.Free != nil {
				rem += *c.Free
			}
			// Sıfır, yalnız üç alan da biliniyorsa söylenir.
			if rem > 0 || c.Free != nil {
				out = append(out, Window{Key: "balance", Scope: ScopeAll, Remaining: &rem, Unit: "usd"})
			}
		}
	}
	if limits == nil {
		return out
	}
	for _, l := range []struct {
		key string
		w   *ccWindow
	}{{"five_hour", limits.FiveHour}, {"week", limits.Weekly}} {
		w := l.w
		if w == nil || w.Used == nil || w.Cap == nil || *w.Cap <= 0 {
			continue
		}
		rem, pct := *w.Cap-*w.Used, *w.Used / *w.Cap * 100
		out = append(out, Window{Key: l.key, Scope: ScopeAll, Used: w.Used, Limit: w.Cap,
			Remaining: &rem, UsedPercent: &pct, Unit: "usd", ResetsAt: resetTime(w.ResetAt),
			Info: !blocking || w.ResetAt == 0.0}) // açık pencere yoksa engellemez
	}
	return out
}

// resetTime, epoch milisaniye ya da RFC3339 değerini okur; yoksa nil.
func resetTime(v any) *time.Time {
	switch x := v.(type) {
	case float64:
		if x > 0 {
			t := time.UnixMilli(int64(x)).UTC()
			return &t
		}
	case string:
		if t, err := time.Parse(time.RFC3339, x); err == nil {
			return &t
		}
	}
	return nil
}

func commandCodeQuota(m *Manager, ctx context.Context, _ config.Provider, key string) ([]Window, string, error) {
	var failed error
	for _, path := range []string{"/v1/billing/credits", "/alpha/billing/credits"} {
		var r struct {
			ccShape
			Data *ccShape `json:"data"`
		}
		err := m.get(ctx, "https://api.commandcode.ai"+path, "Bearer "+key, bodyLimit, &r)
		if err == nil {
			// Alanlar kökte ve "data" altında dağınık gelebilir; tek nesnede birleşir.
			if d := r.Data; d != nil {
				if r.Credits == nil {
					r.Credits = d.Credits
				}
				if r.Limits == nil {
					r.Limits = d.Limits
				}
			}
			if w := r.windows(); len(w) > 0 {
				return w, "", nil
			}
			err = errShape
		}
		// İki uçtan biri yetki hatası verdiyse onu bildir.
		if !isAuth(failed) {
			failed = err
		}
	}
	return nil, "", failed
}

func commandCodeFree(m *Manager, ctx context.Context, key string) []string {
	auth := ""
	if key != "" {
		auth = "Bearer " + key
	}
	return m.modelIDs(ctx, "https://api.commandcode.ai/provider/v1/models", auth)
}

// --- Z.ai ---

// zaiGet: anahtar "Bearer" olmadan gönderilir; hata HTTP 200 içinde de gelebilir.
func (m *Manager) zaiGet(ctx context.Context, path, key string, data any) error {
	var r struct {
		Code    *int            `json:"code"`
		Success *bool           `json:"success"`
		Data    json.RawMessage `json:"data"`
	}
	if err := m.get(ctx, "https://api.z.ai"+path, key, bodyLimit, &r); err != nil {
		return err
	}
	if r.Code != nil && *r.Code != http.StatusOK {
		return codeError(*r.Code)
	}
	if r.Success != nil && !*r.Success || json.Unmarshal(r.Data, data) != nil {
		return errShape
	}
	return nil
}

func zaiQuota(m *Manager, ctx context.Context, p config.Provider, key string) ([]Window, string, error) {
	if u, err := url.Parse(p.BaseURL); err == nil && strings.Contains(u.Path, "/coding") {
		return m.zaiPlan(ctx, key)
	}
	var d struct {
		Available *float64 `json:"availableBalance"`
		Balance   *float64 `json:"balance"`
	}
	if err := m.zaiGet(ctx, "/api/biz/account/query-customer-account-report", key, &d); err != nil {
		return nil, "", err
	}
	// Yalnız bildirilen bütün bakiyeler sıfırsa "boş": ilk pozitif olan gösterilir.
	rem := d.Available
	if rem == nil || *rem <= 0 && d.Balance != nil && *d.Balance > 0 {
		rem = d.Balance
	}
	if rem == nil {
		return nil, "", errShape
	}
	return []Window{{Key: "balance", Scope: ScopeAll, Remaining: rem, Unit: "usd"}}, "", nil
}

func (m *Manager) zaiPlan(ctx context.Context, key string) ([]Window, string, error) {
	var d struct {
		Limits []struct {
			Type       string   `json:"type"`
			Unit       int      `json:"unit"` // belgesiz: 3 = 5 saat, 6 = hafta
			Percentage *float64 `json:"percentage"`
			Current    *float64 `json:"currentValue"`
			Cap        *float64 `json:"usage"`
			Reset      float64  `json:"nextResetTime"`
		} `json:"limits"`
	}
	if err := m.zaiGet(ctx, "/api/monitor/usage/quota/limit", key, &d); err != nil {
		return nil, "", err
	}
	var out []Window
	for _, l := range d.Limits {
		if l.Percentage == nil {
			continue
		}
		w := Window{Key: "day", Scope: ScopeAll, UsedPercent: l.Percentage, Unit: "percent", ResetsAt: resetTime(l.Reset)}
		switch {
		case l.Type != "TOKENS_LIMIT":
			// TIME_LIMIT aylık MCP araç kotasıdır; model çağrılarını engellemez.
			w.Key, w.Info, w.Unit = "month", true, "requests"
			w.Used, w.Limit = l.Current, l.Cap
		case l.Unit == 3:
			w.Key = "five_hour"
		case l.Unit == 6:
			w.Key = "week"
		}
		out = append(out, w)
	}
	if len(out) == 0 {
		return nil, "", errShape
	}
	return out, "", nil
}

// Z.ai model listesi fiyat bildirmiyor; ücretsizler fiyat sayfasından alındı.
func zaiFree(*Manager, context.Context, string) []string {
	return []string{"glm-4.7-flash", "glm-4.5-flash", "glm-4.6v-flash"}
}
