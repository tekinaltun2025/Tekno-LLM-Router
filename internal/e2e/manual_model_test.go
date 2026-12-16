package e2e

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/tekinaltun/llm-router/internal/config"
)

// Sağlayıcının listesinde çıkmayan bir model, yönlendirme sayfasından kimliğiyle
// elle eklenebilmeli: aynı kayıt keşfedilen modellerle aynı biçimde oluşur,
// çift ekleme ve geçersiz kimlik reddedilir.
func TestAddProviderModelManually(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // keyring güvenliği
	f := newModelCheckFixture(t)
	if err := f.h.app.Update(func(c *config.Config) error {
		c.Providers = append(c.Providers, config.Provider{ID: "gx", Name: "GX", Kind: "custom",
			BaseURL: "https://example.invalid/v4", OpenAIBaseURL: "https://example.invalid/v4", AuthStyle: "bearer",
			Enabled: true, SourceURL: "https://example.invalid", VerifiedAt: config.VerifiedAt})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	post := func(provider string, body map[string]any) (int, []byte) {
		resp, b := adminDo(t, "POST", f.url+"/admin/api/providers/"+provider+"/models", mustJSON(body), f.cookies, f.csrf)
		return resp.StatusCode, b
	}

	code, b := post("gx", map[string]any{"upstream_id": " qwen2.5-vl-7b ", "display_name": "Qwen VL"})
	if code != 200 {
		t.Fatalf("ekleme: %d %s", code, b)
	}
	var out struct {
		Model struct {
			ID           string   `json:"id"`
			ProviderID   string   `json:"provider_id"`
			UpstreamID   string   `json:"upstream_id"`
			DisplayName  string   `json:"display_name"`
			Enabled      bool     `json:"enabled"`
			Capabilities []string `json:"capabilities"`
		} `json:"model"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	m := out.Model
	if m.ProviderID != "gx" || m.UpstreamID != "qwen2.5-vl-7b" || m.DisplayName != "Qwen VL" || !m.Enabled {
		t.Fatalf("model alanları yanlış: %+v", m)
	}
	if !strings.Contains(strings.Join(m.Capabilities, ","), "vision") {
		t.Fatalf("görsel modeli adından tanınmalı: %v", m.Capabilities)
	}
	var stored bool
	for _, x := range f.h.app.Config().Models {
		if x.ID == m.ID && x.UpstreamID == "qwen2.5-vl-7b" {
			stored = true
		}
	}
	if !stored {
		t.Fatalf("model yapılandırmaya yazılmadı: %s", m.ID)
	}

	// Görünen ad boşsa kimlik kullanılır.
	if code, b = post("gx", map[string]any{"upstream_id": "glm-5-turbo"}); code != 200 || !strings.Contains(string(b), `"display_name":"glm-5-turbo"`) {
		t.Fatalf("adsız ekleme: %d %s", code, b)
	}
	// Aynı model ikinci kez eklenemez.
	if code, b = post("gx", map[string]any{"upstream_id": "glm-5-turbo"}); code != 409 || !strings.Contains(string(b), "zaten kayıtlı") {
		t.Fatalf("çift ekleme reddedilmeli: %d %s", code, b)
	}
	// Boş, boşluklu ve çok uzun kimlikler reddedilir.
	for _, bad := range []string{"", "   ", "iki kelime", "a\tb", strings.Repeat("x", 201)} {
		if code, b = post("gx", map[string]any{"upstream_id": bad}); code != 400 {
			t.Fatalf("%q reddedilmeli: %d %s", bad, code, b)
		}
	}
	// Bilinmeyen sağlayıcı ve Claude Code köprüsü.
	if code, _ = post("yok", map[string]any{"upstream_id": "m"}); code != 404 {
		t.Fatalf("bilinmeyen sağlayıcı 404 olmalı: %d", code)
	}
	if _, ok := f.h.app.Config().Provider("claudecode"); ok {
		if code, b = post("claudecode", map[string]any{"upstream_id": "m"}); code != 400 {
			t.Fatalf("köprüye elle model eklenmemeli: %d %s", code, b)
		}
	}
}
