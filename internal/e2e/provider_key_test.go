package e2e

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tekinaltun/llm-router/internal/config"
)

// Anahtar yanlış/eksik yapıştırılınca (ör. "kimlik.gizli" anahtarının yalnız kimlik
// kısmı) sağlayıcı 401 döner. Test hatası gönderilen anahtarın uzunluğunu ve son
// dört karakterini söylemeli; anahtarın kendisini yazmamalı.
func TestProviderTest401ShowsKeyShape(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // keyring güvenliği: secret-tool bulunamaz, şifreli kasa kullanılır
	f := newModelCheckFixture(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 401, map[string]any{"error": map[string]any{"code": "401", "message": "token expired or incorrect"}})
	}))
	t.Cleanup(up.Close)
	if err := f.h.app.Update(func(c *config.Config) error {
		c.Providers = append(c.Providers, config.Provider{ID: "gx", Name: "GX", Kind: "custom",
			BaseURL: up.URL + "/v4", OpenAIBaseURL: up.URL + "/v4", AuthStyle: "bearer",
			Enabled: false, AllowPrivate: true, SourceURL: "https://example.invalid", VerifiedAt: config.VerifiedAt})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	key := "0123456789abcdef0123456789abcdef." // 33 karakter: sahte kimlik kısmı + nokta
	resp, b := adminDo(t, "POST", f.url+"/admin/api/providers/gx/key", mustJSON(map[string]any{"api_key": key}), f.cookies, f.csrf)
	if resp.StatusCode != 200 {
		t.Fatalf("anahtar kaydı: %d %s", resp.StatusCode, b)
	}
	resp, b = adminDo(t, "POST", f.url+"/admin/api/providers/gx/test", mustJSON(map[string]any{}), f.cookies, f.csrf)
	var out struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	_ = json.Unmarshal(b, &out)
	if resp.StatusCode != 502 || out.OK {
		t.Fatalf("sınama başarısız olmalıydı: %d %s", resp.StatusCode, b)
	}
	for _, want := range []string{"HTTP 401", "33 karakter", "…def."} {
		if !strings.Contains(out.Error, want) {
			t.Fatalf("hata %q içermeli: %s", want, out.Error)
		}
	}
	if strings.Contains(string(b), key) {
		t.Fatalf("anahtarın kendisi yanıta sızmamalı: %s", b)
	}
}

// LM Studio kartı anahtarsızdır; ağdaki Magnitude gibi anahtar isteyen bir sunucuya
// bağlanılacaksa kutuya yazılan anahtar Bearer olarak gider.
func TestLMStudioProviderAcceptsOptionalKey(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // keyring güvenliği
	f := newModelCheckFixture(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer magnitude-key" {
			writeJSON(w, 401, map[string]any{"error": map[string]any{"message": "A Magnitude API key is required from other devices."}})
			return
		}
		writeJSON(w, 200, map[string]any{"object": "list", "data": []any{map[string]any{"id": "qwen-local"}}})
	}))
	t.Cleanup(up.Close)
	if err := f.h.app.Update(func(c *config.Config) error {
		c.Providers = append(c.Providers, config.Provider{ID: "lmx", Name: "LMX", Kind: "lmstudio",
			BaseURL: up.URL + "/v1", AuthStyle: "none", Enabled: true, AllowPrivate: true,
			SourceURL: "https://example.invalid", VerifiedAt: config.VerifiedAt})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Anahtarsız: sunucunun 401'i görünür.
	resp, b := adminDo(t, "POST", f.url+"/admin/api/providers/lmx/test", mustJSON(map[string]any{}), f.cookies, f.csrf)
	if resp.StatusCode != 502 || !strings.Contains(string(b), "Magnitude API key is required") {
		t.Fatalf("anahtarsız sınama 401 vermeliydi: %d %s", resp.StatusCode, b)
	}
	// Anahtar kaydedilir, sınama geçer ve model eklenir.
	resp, b = adminDo(t, "POST", f.url+"/admin/api/providers/lmx/key", mustJSON(map[string]any{"api_key": "magnitude-key"}), f.cookies, f.csrf)
	if resp.StatusCode != 200 {
		t.Fatalf("anahtar kaydı: %d %s", resp.StatusCode, b)
	}
	resp, b = adminDo(t, "POST", f.url+"/admin/api/providers/lmx/test", mustJSON(map[string]any{}), f.cookies, f.csrf)
	var out struct {
		OK          bool `json:"ok"`
		ModelsAdded int  `json:"models_added"`
	}
	_ = json.Unmarshal(b, &out)
	if resp.StatusCode != 200 || !out.OK || out.ModelsAdded < 1 {
		t.Fatalf("anahtarlı sınama geçmeliydi: %d %s", resp.StatusCode, b)
	}
}
