package admin

import (
	"net/http"
	"testing"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
)

func noAutoAddFixture(t *testing.T, on bool) (has func(upstream string) (bool, bool), srv *Server, base string) {
	t.Helper()
	app, srv := testApp(t)
	up := jsonServer(t, func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, 200, map[string]any{"data": []any{map[string]any{"id": "yeni"}}})
	})
	pointCustomTestAt(t, app, up.URL+"/v1")
	if err := app.Update(func(c *config.Config) error {
		c.Providers[provIdx(c, "custom-test")].NoAutoAdd = on
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	has = func(upstream string) (bool, bool) {
		for _, m := range app.Config().Models {
			if m.UpstreamID == upstream {
				return true, m.Enabled
			}
		}
		return false, false
	}
	return has, srv, up.URL + "/v1"
}

func runListCheck(t *testing.T, srv *Server) {
	t.Helper()
	if !srv.startCheck("list", "", "manual") {
		t.Fatal("check did not start")
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		srv.checkMu.Lock()
		running := srv.check.Running
		srv.checkMu.Unlock()
		if !running {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("check did not finish")
}

// Açıkken saatlik denetim yeni model eklemez ama listeden düşeni yine kapatır.
func TestNoAutoAddModelCheck(t *testing.T) {
	for _, on := range []bool{true, false} {
		has, srv, _ := noAutoAddFixture(t, on)
		runListCheck(t, srv)
		if ok, _ := has("yeni"); ok == on {
			t.Fatalf("no_auto_add=%v: yeni model var mı = %v", on, ok)
		}
		if _, enabled := has("model"); enabled {
			t.Fatalf("no_auto_add=%v: listeden düşen model açık kaldı", on)
		}
	}
}

// Sağlayıcı sınaması da (yeniden etkinleştirmede çalışır) yeni model eklemez; elle keşif ekler.
func TestNoAutoAddProviderTestAndManualDiscover(t *testing.T) {
	has, srv, base := noAutoAddFixture(t, true)
	pv := map[string]string{"id": "custom-test"}
	rec := call(t, srv.testProvider, "POST", map[string]any{"base_url": base, "allow_private": true}, pv)
	if rec.Code != 200 {
		t.Fatalf("test: %d %s", rec.Code, rec.Body.String())
	}
	if ok, _ := has("yeni"); ok {
		t.Fatal("sağlayıcı sınaması model ekledi")
	}
	if rec := call(t, srv.discoverProviderModels, "POST", nil, pv); rec.Code != 200 {
		t.Fatalf("discover: %d %s", rec.Code, rec.Body.String())
	}
	if ok, _ := has("yeni"); !ok {
		t.Fatal("elle keşif model eklemedi")
	}
	if p, _ := srv.App.Config().Provider("custom-test"); !p.NoAutoAdd {
		t.Fatal("elle keşif ayarı sildi")
	}
}
