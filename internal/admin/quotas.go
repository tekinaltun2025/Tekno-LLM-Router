package admin

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/guard"
)

// claudeWindow, Claude aboneliğinin bir kayan kota penceresidir (yüzde 0-100).
type claudeWindow struct {
	Key         string  `json:"key"`
	Utilization float64 `json:"utilization"`
	ResetsAt    string  `json:"resets_at,omitempty"`
}

type claudeQuota struct {
	OK        bool           `json:"ok"`
	Error     string         `json:"error,omitempty"`
	Plan      string         `json:"plan,omitempty"`
	Windows   []claudeWindow `json:"windows,omitempty"`
	FetchedAt string         `json:"fetched_at,omitempty"`
	Login     bool           `json:"-"` // hata giriş eksikliğinden
}

// refreshGap: ?refresh=1 ile zorlanan yenilemeler arasındaki en kısa süre.
const refreshGap = 10 * time.Second

// cacheServes, önbellek yanıtının dönülüp dönülmeyeceğini söyler. Başarılı sonuç
// ttl boyunca; HATA sonucu normal isteklerde hiç önbellekten verilmez (hemen
// yeniden denenir). Zorla yenilemede (?refresh=1) son sonuç ne olursa olsun
// refreshGap içinde yeniden kullanılır.
func cacheServes(force bool, at time.Time, have, lastOK bool, ttl time.Duration) bool {
	if !have {
		return false
	}
	age := time.Since(at)
	if force {
		return age < refreshGap
	}
	return lastOK && age < ttl
}

var (
	claudeMu    sync.Mutex
	claudeCache claudeQuota
	claudeAt    time.Time
)

// readClaudeToken, bu makinedeki Claude Code girişinden erişim anahtarını okur.
// Anahtar yalnız bellekte tutulur; yenilenmez, kaydedilmez, yanıta yazılmaz.
func readClaudeToken() (token, plan string, err error) {
	home, herr := os.UserHomeDir()
	if herr != nil {
		return "", "", herr
	}
	b, err := os.ReadFile(filepath.Join(home, ".claude", ".credentials.json"))
	if err != nil {
		return "", "", fmt.Errorf("Claude Code girişi bulunamadı (%s)", filepath.Join("~", ".claude", ".credentials.json"))
	}
	var f struct {
		O struct {
			Access string `json:"accessToken"`
			Expiry int64  `json:"expiresAt"`
			Plan   string `json:"subscriptionType"`
		} `json:"claudeAiOauth"`
	}
	if json.Unmarshal(b, &f) != nil || f.O.Access == "" {
		return "", "", fmt.Errorf("Claude Code aboneliğiyle giriş yapılmamış")
	}
	if f.O.Expiry > 0 && time.Now().UnixMilli() >= f.O.Expiry {
		return "", f.O.Plan, fmt.Errorf("Claude Code oturumunun süresi dolmuş; Claude Code'u bir kez açıp yenileyin")
	}
	return f.O.Access, f.O.Plan, nil
}

// fetchClaudeQuota, Claude Code'un kullanım ekranının kullandığı resmî olmayan
// uçtan kayan pencere yüzdelerini alır. Sonuç 60 sn önbelleğe alınır.
func fetchClaudeQuota(force bool) claudeQuota {
	claudeMu.Lock()
	defer claudeMu.Unlock()
	if cacheServes(force, claudeAt, claudeCache.FetchedAt != "", claudeCache.OK, 60*time.Second) {
		return claudeCache
	}
	q := claudeQuota{FetchedAt: time.Now().UTC().Format(time.RFC3339)}
	finish := func() claudeQuota { claudeCache, claudeAt = q, time.Now(); return q }
	token, plan, err := readClaudeToken()
	q.Plan = plan
	if err != nil {
		q.Error, q.Login = err.Error(), true
		return finish()
	}
	req, _ := http.NewRequest(http.MethodGet, "https://api.anthropic.com/api/oauth/usage", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("anthropic-beta", "oauth-2025-04-20")
	req.Header.Set("Accept", "application/json")
	resp, err := guard.SafeClient(false, 10*time.Second).Do(req)
	if err != nil {
		q.Error = "Kota sorgulanamadı: " + err.Error()
		return finish()
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != 200 {
		q.Login = resp.StatusCode == 401 || resp.StatusCode == 403
		q.Error = fmt.Sprintf("Kota uçu HTTP %d döndü (resmî olmayan uç değişmiş olabilir)", resp.StatusCode)
		return finish()
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal(body, &raw) != nil {
		q.Error = "Kota yanıtı okunamadı"
		return finish()
	}
	for _, key := range []string{"five_hour", "seven_day", "seven_day_opus", "seven_day_sonnet"} {
		var w struct {
			Utilization *float64 `json:"utilization"`
			ResetsAt    *string  `json:"resets_at"`
		}
		if json.Unmarshal(raw[key], &w) != nil || w.Utilization == nil {
			continue
		}
		cw := claudeWindow{Key: key, Utilization: *w.Utilization}
		if w.ResetsAt != nil {
			cw.ResetsAt = *w.ResetsAt
		}
		q.Windows = append(q.Windows, cw)
	}
	if len(q.Windows) == 0 {
		q.Error = "Bu hesap türü için kota verisi dönmedi"
		return finish()
	}
	q.OK = true
	return finish()
}

// getQuotas: Claude abonelik kotası + elle girilen kotalar + sağlayıcı başına ölçülen kullanım
// + otomatik kota durumu (auto, providers).
func (s *Server) getQuotas(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	cfg := s.App.Config()
	type usage struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		Kind        string `json:"kind"`
		RequestsDay int64  `json:"requests_day"`
		TokensDay   int64  `json:"tokens_day"`
		TokensMonth int64  `json:"tokens_month"`
		RequestsMin int64  `json:"requests_minute"`
	}
	var use []usage
	for _, p := range cfg.Providers {
		u := s.App.Limits.ProviderUsage(p.ID)
		use = append(use, usage{ID: p.ID, Name: p.Name, Kind: p.Kind, RequestsDay: u.RequestsDay,
			TokensDay: u.TokensDay, TokensMonth: u.TokensMonth, RequestsMin: u.RequestsMinute})
	}
	// Dış kaynaklar paralel sorgulanır; biri yavaşsa diğerlerini beklemez.
	force := r.URL.Query().Get("refresh") == "1"
	var cl claudeQuota
	var cc, bl extQuota
	var wg sync.WaitGroup
	wg.Add(3)
	go func() { defer wg.Done(); cl = fetchClaudeQuota(force) }()
	go func() { defer wg.Done(); cc = s.fetchCommandCodeQuota(force) }()
	go func() { defer wg.Done(); bl = fetchBailianQuota(force) }()
	if force {
		wg.Add(1)
		go func() { defer wg.Done(); s.App.Quota.Refresh(r.Context()) }()
	}
	wg.Wait()
	// Token Plan sağlayıcısı varsa panelin giriş komutu da onun bölgesine göre olur.
	if i := slices.IndexFunc(cfg.Providers, func(p config.Provider) bool { return p.Enabled && isTokenPlan(p) }); i >= 0 && (bl.State == "missing" || bl.State == "login") {
		bl.Hint = tokenPlanLoginHint(cfg.Providers[i])
	}
	lastRun := rfc3339(s.App.Quota.LastRun())
	WriteJSON(w, 200, map[string]any{
		"claude":      cl,
		"commandcode": cc,
		"bailian":     bl,
		"manual":      cfg.Quotas, "usage": use,
		"auto":      map[string]any{"interval_minutes": s.App.Quota.Interval(), "last_run": lastRun},
		"providers": s.quotaProviders(),
	})
}

func (s *Server) putQuotas(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var body struct {
		Quotas []config.Quota `json:"quotas"`
	}
	if err := decode(r, &body); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	for i := range body.Quotas {
		q := &body.Quotas[i]
		q.Name = strings.TrimSpace(q.Name)
		if q.ID == "" {
			q.ID = newID("q_")
		}
	}
	err := s.App.Update(func(c *config.Config) error { c.Quotas = body.Quotas; return nil })
	if err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	s.App.Store.Audit("admin", "quotas_update", fmt.Sprintf("count=%d", len(body.Quotas)))
	WriteJSON(w, 200, map[string]any{"ok": true})
}
