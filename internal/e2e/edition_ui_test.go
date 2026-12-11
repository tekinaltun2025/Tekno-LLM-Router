//go:build !noui

package e2e

import (
	"strings"
	"testing"
)

// Tarayıcı arayüzü olan sürümlerde "/" uygulama kabuğunu, /app.js betiği verir.
func TestBrowserUIServed(t *testing.T) {
	h := newHarness(t, opts{})
	ad, _, _ := adminLogin(t, h, "pw-edition-ui-123")
	code, ct, body := edGet(t, ad.URL+"/")
	if code != 200 || !strings.HasPrefix(ct, "text/html") || !strings.Contains(body, `id="app"`) {
		t.Fatalf("/ = %d %q (kabuk yok)", code, ct)
	}
	if code, _, _ := edGet(t, ad.URL+"/app.js"); code != 200 {
		t.Fatalf("/app.js = %d", code)
	}
}
