package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
)

// "−" düğmesi modeli katalogdan tamamen siler: yönlendirmelerden ve kural
// zincirlerinden çıkar, "Modelleri getir" geri eklemez, Elle ekle geri getirir.
func TestRemoveCatalogModelLifecycle(t *testing.T) {
	app, srv := testApp(t)
	up := jsonServer(t, func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, 200, map[string]any{"data": []any{map[string]any{"id": "alpha"}, map[string]any{"id": "beta"}}})
	})
	pointCustomTestAt(t, app, up.URL+"/v1")
	discover := func() {
		t.Helper()
		p, _ := app.Config().Provider("custom-test")
		if _, err := srv.discoverModels(context.Background(), p); err != nil {
			t.Fatal(err)
		}
	}
	discover()
	find := func(upstream string) (core.Model, bool) {
		for _, m := range app.Config().Models {
			if m.ProviderID == "custom-test" && m.UpstreamID == upstream {
				return m, true
			}
		}
		return core.Model{}, false
	}
	count := func(upstream string) (n int) {
		for _, m := range app.Config().Models {
			if m.ProviderID == "custom-test" && m.UpstreamID == upstream {
				n++
			}
		}
		return n
	}
	a, _ := find("alpha")
	b, _ := find("beta")
	if a.ID == "" || b.ID == "" {
		t.Fatalf("keşif iki modeli eklemeliydi: %q %q", a.ID, b.ID)
	}
	if err := app.Update(func(c *config.Config) error {
		c.Routing.Routes = []config.CustomRoute{{Name: "t1", Mode: "fallback", Models: []string{a.ID, b.ID}}}
		c.Routing.Rules = []config.RouteRule{
			{Task: core.TaskDefault, Tier: core.TierEconomy, Primary: a.ID, Effort: "low", Fallbacks: []string{b.ID}},
			{Task: core.TaskDefault, Tier: core.TierBalanced, Primary: b.ID, Effort: "low"},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	remove := func(id string) (int, string) {
		t.Helper()
		req := httptest.NewRequest("POST", "/admin/api/models/remove", strings.NewReader(`{"id":"`+id+`"}`))
		rec := httptest.NewRecorder()
		srv.removeCatalogModel(rec, req, sessionCtx{})
		return rec.Code, rec.Body.String()
	}

	// Yedeği olmayan kuralın tek modeli silinemez; hiçbir şey değişmez.
	if code, body := remove(b.ID); code != 409 || !strings.Contains(body, "yalnız bu modeli") {
		t.Fatalf("kuralın tek modeli reddedilmeli: %d %s", code, body)
	}
	if count("beta") != 1 || len(app.Config().Routing.Routes[0].Models) != 2 {
		t.Fatal("reddedilen silme hiçbir şeyi değiştirmemeli")
	}
	if code, _ := remove("yok/yok"); code != 404 {
		t.Fatalf("bilinmeyen model 404 olmalı: %d", code)
	}

	// alpha silinir: katalogdan, yönlendirmeden ve kural zincirinden çıkar.
	if code, body := remove(a.ID); code != 200 || !strings.Contains(body, `"t1"`) {
		t.Fatalf("silme: %d %s", code, body)
	}
	c := app.Config()
	if count("alpha") != 0 {
		t.Fatal("alpha katalogda kalmamalı")
	}
	if got := c.Routing.Routes[0].Models; len(got) != 1 || got[0] != b.ID {
		t.Fatalf("t1 yalnız beta kalmalı: %v", got)
	}
	if r0 := c.Routing.Rules[0]; r0.Primary != b.ID || len(r0.Fallbacks) != 0 {
		t.Fatalf("kuralın birincili beta'ya geçmeli: %+v", r0)
	}

	// Modelleri getir silineni geri eklemez; diğerleri etkilenmez.
	discover()
	if count("alpha") != 0 || count("beta") != 1 {
		t.Fatalf("keşif silineni geri eklememeli: alpha=%d beta=%d", count("alpha"), count("beta"))
	}
	// Silinenler listesi diske yazılır ve yeniden yüklenir (bilinmeyen alan hatası yok).
	re, _, err := config.Load(app.CfgPath, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := re.RemovedModels["custom-test"]; len(got) != 1 || got[0] != "alpha" {
		t.Fatalf("silinenler listesi kalıcı değil: %v", re.RemovedModels)
	}

	// Elle ekle modeli geri getirir ve listeden çıkarır; keşif tekrar çoğaltmaz.
	req := httptest.NewRequest("POST", "/admin/api/providers/custom-test/models", strings.NewReader(`{"upstream_id":"alpha"}`))
	req.SetPathValue("id", "custom-test")
	rec := httptest.NewRecorder()
	srv.addProviderModel(rec, req, sessionCtx{})
	if rec.Code != 200 {
		t.Fatalf("elle ekleme: %d %s", rec.Code, rec.Body.String())
	}
	discover()
	if count("alpha") != 1 || len(app.Config().RemovedModels) != 0 {
		t.Fatalf("elle eklenen alpha bir kez durmalı, liste boşalmalı: n=%d liste=%v", count("alpha"), app.Config().RemovedModels)
	}

	// Sağlayıcı silinince onun silinenler listesi de gider.
	if err := app.Update(func(c *config.Config) error {
		c.RemovedModels = map[string][]string{"custom-test": {"x"}}
		c.Routing.Rules, c.Routing.Routes = nil, nil // silmeyi kural engellemesin
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	dreq := httptest.NewRequest("DELETE", "/admin/api/providers/custom-test", nil)
	dreq.SetPathValue("id", "custom-test")
	drec := httptest.NewRecorder()
	srv.deleteProvider(drec, dreq, sessionCtx{})
	if drec.Code != 200 {
		t.Fatalf("sağlayıcı silme: %d %s", drec.Code, drec.Body.String())
	}
	if _, ok := app.Config().RemovedModels["custom-test"]; ok {
		t.Fatalf("sağlayıcı silinince silinenler listesi kalmamalı: %v", app.Config().RemovedModels)
	}
}

// Claude Code köprüsünün modelleri köprüden gelir; silinemez (ensureClaudeCode geri ekler).
func TestRemoveCatalogModelRejectsClaudeCodeBridge(t *testing.T) {
	app, srv := testApp(t)
	if p, ok := app.Config().Provider("claudecode"); !ok || p.Kind != "claudecode" {
		t.Fatal("köprü sağlayıcısı yapılandırmada hazır olmalı")
	}
	req := httptest.NewRequest("POST", "/admin/api/models/remove", strings.NewReader(`{"id":"claudecode/opus"}`))
	rec := httptest.NewRecorder()
	srv.removeCatalogModel(rec, req, sessionCtx{})
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "köprü") {
		t.Fatalf("köprü modeli reddedilmeli: %d %s", rec.Code, rec.Body.String())
	}
}
