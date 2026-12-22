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

// Yönlendirme sayfasındaki "modeli gizle" (−) düğmesi, Gizlenenler bölümü (Geri getir,
// Kalıcı sil): betik düğmeleri kurar, metin anahtarları hem Türkçe hem İngilizce blokta tanımlıdır.
func TestRoutingHideModelWired(t *testing.T) {
	h := newHarness(t, opts{})
	ad, _, _ := adminLogin(t, h, "pw-edition-ui-123")
	_, _, app := edGet(t, ad.URL+"/app.js")
	_, _, i18n := edGet(t, ad.URL+"/i18n.js")
	for _, k := range []string{"hide_model", "model_hidden", "hidden_models", "unhide_model", "model_unhidden", "delete_model_forever",
		"remove_model", "remove_model_confirm", "model_removed", "remove_model_bridge"} {
		if !strings.Contains(app, `t("`+k+`")`) {
			t.Errorf("app.js %q anahtarını kullanmıyor", k)
		}
		if n := strings.Count(i18n, "    "+k+":"); n != 2 {
			t.Errorf("i18n.js %q anahtarını %d kez tanımlıyor, 2 (tr+en) olmalı", k, n)
		}
	}
}
