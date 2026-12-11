package e2e

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/tekinaltun/llm-router/internal/edition"
)

// Tema kimliği: dört geçerli değer kabul edilir, bilinmeyen 400 döner,
// değer "me" yanıtında ve kalıcı yapılandırmada görünür.
func TestThemeSettingAndMe(t *testing.T) {
	h := newHarness(t, opts{})
	ad, cookies, csrf := adminLogin(t, h, "pw-theme-123")

	getTheme := func() string {
		resp, b := adminDo(t, "GET", ad.URL+"/admin/api/me", nil, cookies, "")
		if resp.StatusCode != 200 {
			t.Fatalf("me %d %s", resp.StatusCode, b)
		}
		var me struct {
			Theme string `json:"theme"`
		}
		if err := json.Unmarshal(b, &me); err != nil {
			t.Fatal(err)
		}
		return me.Theme
	}
	if got := getTheme(); got != "prizma" {
		t.Fatalf("default theme = %q", got)
	}
	for _, id := range []string{"sinyal-gece", "prizma", "klasik", "sinyal"} {
		resp, b := adminDo(t, "PUT", ad.URL+"/admin/api/settings", []byte(`{"theme":"`+id+`"}`), cookies, csrf)
		if resp.StatusCode != 200 {
			t.Fatalf("theme %s: %d %s", id, resp.StatusCode, b)
		}
		if got := getTheme(); got != id {
			t.Fatalf("me theme = %q, want %q", got, id)
		}
		if got := h.app.Config().Theme; got != id {
			t.Fatalf("config theme = %q, want %q", got, id)
		}
	}
	// Bilinmeyen kimlik reddedilir ve önceki değer korunur.
	for _, bad := range []string{"neon", "Sinyal", "Prizma", "../klasik", "sinyal "} {
		resp, _ := adminDo(t, "PUT", ad.URL+"/admin/api/settings", []byte(`{"theme":"`+bad+`"}`), cookies, csrf)
		if resp.StatusCode != 400 {
			t.Fatalf("theme %q: status %d, want 400", bad, resp.StatusCode)
		}
	}
	if got := getTheme(); got != "sinyal" {
		t.Fatalf("theme changed after rejected values: %q", got)
	}
	// Tema alanı olmayan ayar kaydı temayı değiştirmez.
	resp, b := adminDo(t, "PUT", ad.URL+"/admin/api/settings", []byte(`{"theme":"klasik"}`), cookies, csrf)
	if resp.StatusCode != 200 {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	resp, b = adminDo(t, "PUT", ad.URL+"/admin/api/settings", []byte(`{"language":"en"}`), cookies, csrf)
	if resp.StatusCode != 200 {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	if got := getTheme(); got != "klasik" {
		t.Fatalf("language save reset theme: %q", got)
	}
}

// Yeni varlıklar doğru içerik türüyle, oturum açmadan sunulur.
func TestThemeAssetsServed(t *testing.T) {
	if !edition.HasUI {
		t.Skip("noui: tarayıcı arayüzü gömülü değil (bkz. edition_noui_test.go)")
	}
	h := newHarness(t, opts{})
	ad, _, _ := adminLogin(t, h, "pw-theme-123")
	cases := []struct{ path, ct, marker string }{
		{"/theme-sinyal.css", "text/css", "--ground"},
		{"/theme-prizma.css", "text/css", "--ground-0"},
		{"/theme-picker.css", "text/css", ".theme-card"},
		{"/overview.css", "text/css", ".area-plot"},
		{"/theme.js", "application/javascript", "LLMRTheme"},
		{"/basic.js", "application/javascript", "setUIMode"},
	}
	for _, c := range cases {
		resp, b := adminDo(t, "GET", ad.URL+c.path, nil, nil, "")
		if resp.StatusCode != 200 {
			t.Fatalf("%s: %d", c.path, resp.StatusCode)
		}
		if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, c.ct) {
			t.Fatalf("%s: content-type %q", c.path, ct)
		}
		if !strings.Contains(string(b), c.marker) {
			t.Fatalf("%s: marker %q missing", c.path, c.marker)
		}
		if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") || strings.Contains(csp, "unsafe-eval") {
			t.Fatalf("%s: unexpected CSP %q", c.path, csp)
		}
	}
	// index, stil bağlantılarını ve tema betiğini içerir; satır içi betik yok.
	resp, b := adminDo(t, "GET", ad.URL+"/", nil, nil, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("index %d", resp.StatusCode)
	}
	idx := string(b)
	for _, want := range []string{`href="/style.css" data-theme-css="klasik"`, `href="/theme-sinyal.css" data-theme-css="sinyal"`, `href="/theme-prizma.css" data-theme-css="prizma"`, `href="/theme-picker.css"`, `src="/theme.js"`} {
		if !strings.Contains(idx, want) {
			t.Fatalf("index.html lacks %s", want)
		}
	}
	for _, part := range strings.Split(idx, "<script")[1:] {
		if !strings.HasPrefix(strings.TrimSpace(part), "src=") {
			t.Fatalf("inline script found: <script%.40s", part)
		}
	}
}
