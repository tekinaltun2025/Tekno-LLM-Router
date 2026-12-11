//go:build noui

package e2e

import (
	"strings"
	"testing"

	"github.com/tekinaltun/llm-router/internal/edition"
)

// noui (CLI paketi): "/" düz metin açıklama, varlıklar 404, yönetim API'si çalışır.
func TestNoUIEdition(t *testing.T) {
	if edition.Name != "cli" || edition.HasUI || !edition.HasCLI {
		t.Fatalf("noui = CLI sürümü: %q ui=%v cli=%v", edition.Name, edition.HasUI, edition.HasCLI)
	}
	h := newHarness(t, opts{})
	// adminLogin, POST /admin/api/login'in çalıştığını da doğrular.
	ad, cookies, _ := adminLogin(t, h, "pw-edition-noui-123")

	code, ct, body := edGet(t, ad.URL+"/")
	if code != 200 || ct != "text/plain; charset=utf-8" {
		t.Fatalf("/ = %d %q", code, ct)
	}
	for _, want := range []string{"llm-router tui", "browser interface", "tarayici arayuzu"} {
		if !strings.Contains(body, want) {
			t.Errorf("açıklamada %q yok:\n%s", want, body)
		}
	}
	if strings.Contains(body, "<html") {
		t.Error("noui: HTML kabuğu gömülü olmamalı")
	}
	for _, p := range []string{"/app.js", "/basic.js", "/style.css", "/i18n.js", "/theme.js", "/overview.css", "/nope"} {
		if code, _, _ := edGet(t, ad.URL+p); code != 404 {
			t.Errorf("%s = %d, 404 beklenir", p, code)
		}
	}
	// Yönetim API'si çalışmaya devam eder (CLI buna dayanır).
	resp, b := adminDo(t, "GET", ad.URL+"/admin/api/overview", nil, cookies, "")
	if resp.StatusCode != 200 {
		t.Fatalf("overview %d %s", resp.StatusCode, b)
	}
	// Güvenlik başlıkları aynı kalır.
	if resp.Header.Get("X-Frame-Options") != "DENY" || resp.Header.Get("Content-Security-Policy") == "" {
		t.Error("güvenlik başlıkları eksik")
	}
}
