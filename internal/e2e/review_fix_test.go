package e2e

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
)

// Model kontrolü: elle kapatılmış model listeden düşme döngüsünde açılmış/otomatik
// kapalı işaretlenmez; yönlendirmeden çıkarılan model sonradan yeniden açılırsa
// eski yönlendirmesine geri eklenir.
func TestModelCheckManualOffUntouchedAndRelistedModelRestored(t *testing.T) {
	f := newModelCheckFixture(t)
	var flakyOK atomic.Bool
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			writeJSON(w, 200, map[string]any{"object": "list", "data": []any{map[string]any{"id": "present"}, map[string]any{"id": "flaky"}}})
			return
		}
		var req struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Model == "flaky" && !flakyOK.Load() {
			writeJSON(w, 404, map[string]any{"error": map[string]any{"message": "model not found"}})
			return
		}
		writeJSON(w, 200, map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": "12"}}}})
	}))
	t.Cleanup(up.Close)
	mk := func(id, up string, enabled bool) core.Model {
		return core.Model{ID: id, ProviderID: "tg", UpstreamID: up, DisplayName: id, ContextWindow: 100000, MaxOutput: 4096,
			Capabilities: []string{core.CapText, core.CapTools}, Quality: core.TierEconomy, Speed: "fast", Enabled: enabled,
			SourceURL: "https://example.invalid", VerifiedAt: config.VerifiedAt}
	}
	if err := f.h.app.Update(func(c *config.Config) error {
		c.Providers = append(c.Providers, config.Provider{ID: "tg", Name: "TG", Kind: "custom",
			BaseURL: up.URL + "/v1", OpenAIBaseURL: up.URL + "/v1", AuthStyle: "none", Enabled: true, AllowPrivate: true,
			SourceURL: "https://example.invalid", VerifiedAt: config.VerifiedAt})
		c.Models = append(c.Models, mk("tg/present", "present", true), mk("tg/flaky", "flaky", true), mk("tg/manual", "manual", false))
		c.Routing.Routes = append(c.Routing.Routes, config.CustomRoute{Name: "r2", Mode: "fallback", Models: []string{"tg/present", "tg/flaky"}})
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// 1) flaky 404 verir: kapanır ve r2'den çıkar. Elle kapalı model olduğu gibi kalır.
	f.runCheck(t)
	cfg := f.h.app.Config()
	if m := modelByID(cfg, "tg/flaky"); m.Enabled || !m.AutoDisabled {
		t.Fatalf("flaky should be auto-disabled: %+v", m)
	}
	if got := strings.Join(routeModels(cfg, "r2"), ","); got != "tg/present" {
		t.Fatalf("r2 = %s", got)
	}
	if m := modelByID(cfg, "tg/manual"); m.Enabled || m.AutoDisabled {
		t.Fatalf("manually disabled model was touched: enabled=%v auto=%v", m.Enabled, m.AutoDisabled)
	}

	// 2) flaky düzelir: yeniden açılır ve eski yönlendirmesine geri eklenir.
	flakyOK.Store(true)
	f.runCheck(t)
	cfg = f.h.app.Config()
	if m := modelByID(cfg, "tg/flaky"); !m.Enabled || m.AutoDisabled {
		t.Fatalf("flaky should be re-enabled: %+v", m)
	}
	if got := strings.Join(routeModels(cfg, "r2"), ","); got != "tg/present,tg/flaky" {
		t.Fatalf("r2 after recovery = %s, want tg/present,tg/flaky", got)
	}
	if m := modelByID(cfg, "tg/manual"); m.Enabled || m.AutoDisabled {
		t.Fatalf("manually disabled model changed on second run: %+v", m)
	}
	// Geri ekleme kaydı tüketildi: yeniden çalıştırmak tekrar eklemez.
	f.runCheck(t)
	if got := strings.Join(routeModels(f.h.app.Config(), "r2"), ","); got != "tg/present,tg/flaky" {
		t.Fatalf("r2 after third run = %s", got)
	}
}
