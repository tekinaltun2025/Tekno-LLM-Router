package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tekinaltun/llm-router/internal/core"
)

func TestDefaultConfigValidates(t *testing.T) {
	c := Default()
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	if len(c.Routing.Rules) != 15 {
		t.Fatalf("expected 5x3 routes, got %d", len(c.Routing.Rules))
	}
	for _, m := range c.Models {
		if m.SourceURL == "" || m.VerifiedAt == "" {
			t.Fatalf("model %s has no provenance", m.ID)
		}
	}
}

func TestSaveLoadRoundTripAndPermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	c := Default()
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("config mode %o", st.Mode().Perm())
	}
	loaded, created, err := Load(path, false)
	if err != nil || created {
		t.Fatal(err, created)
	}
	if loaded.APIPort != c.APIPort || len(loaded.Models) != len(c.Models) {
		t.Fatal("round trip changed settings")
	}
	b, _ := os.ReadFile(path)
	lower := strings.ToLower(string(b))
	for _, secret := range []string{`"api_key":`, `"password":`, "sk-", "llmr_"} {
		if strings.Contains(lower, secret) {
			t.Fatalf("config contains a secret-looking field %q", secret)
		}
	}
}

func TestOllamaConfigMigratesToLMStudio(t *testing.T) {
	c := Default()
	var providers []Provider
	for _, p := range c.Providers {
		if p.ID != "lmstudio" {
			providers = append(providers, p)
		}
	}
	c.Providers = append(providers, Provider{
		ID: "ollama", Name: "Ollama (local)", Kind: "ollama",
		BaseURL: "http://127.0.0.1:11434/v1", AuthStyle: "none", Enabled: true,
	})
	c.Models = append(c.Models, core.Model{
		ID: "ollama/qwen3:8b", ProviderID: "ollama", UpstreamID: "qwen3:8b",
		ContextWindow: 32768, SourceURL: "https://ollama.com/library/qwen3", VerifiedAt: VerifiedAt,
	})
	c.Normalize()
	if _, ok := c.Provider("ollama"); ok {
		t.Fatal("retired ollama provider survived normalization")
	}
	p, ok := c.Provider("lmstudio")
	if !ok || p.Kind != "lmstudio" || p.BaseURL != "http://127.0.0.1:1234/v1" || p.AuthStyle != "none" {
		t.Fatalf("lmstudio migration produced %+v", p)
	}
	for _, m := range c.Models {
		if m.ProviderID == "ollama" {
			t.Fatalf("model %s still points at ollama", m.ID)
		}
	}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestLoadPersistsOllamaMigration(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	c := Default()
	var providers []Provider
	for _, p := range c.Providers {
		if p.ID != "lmstudio" {
			providers = append(providers, p)
		}
	}
	c.Providers = append(providers, Provider{
		ID: "ollama", Name: "Ollama (local)", Kind: "ollama",
		BaseURL: "http://127.0.0.1:11434/v1", AuthStyle: "none", Enabled: true,
	})
	c.Models = nil
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, _, err := Load(path, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := loaded.Provider("lmstudio"); !ok {
		t.Fatal("loaded config has no lmstudio provider")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"ollama"`) {
		t.Fatal("migration was not persisted to disk")
	}
}

func TestClaudeCodeProviderAndModelsSeeded(t *testing.T) {
	c := Default()
	p, ok := c.Provider("claudecode")
	if !ok || p.Kind != "claudecode" || p.BaseURL != "http://127.0.0.1:8791/v1" || p.AuthStyle != "none" {
		t.Fatalf("claudecode provider = %+v", p)
	}
	for _, id := range []string{"claudecode/sonnet", "claudecode/opus", "claudecode/haiku"} {
		if _, ok := c.Model(id); !ok {
			t.Fatalf("%s modeli yok", id)
		}
	}
}

func TestClaudeCodeAddedToExistingConfig(t *testing.T) {
	c := Default()
	var providers []Provider
	for _, p := range c.Providers {
		if p.ID != "claudecode" {
			providers = append(providers, p)
		}
	}
	c.Providers = providers
	var models []core.Model
	for _, m := range c.Models {
		if m.ProviderID != "claudecode" {
			models = append(models, m)
		}
	}
	c.Models = models
	c.Normalize()
	if _, ok := c.Provider("claudecode"); !ok {
		t.Fatal("claudecode sağlayıcısı eklenmedi")
	}
	if _, ok := c.Model("claudecode/sonnet"); !ok {
		t.Fatal("claudecode modeli eklenmedi")
	}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestOpenRouterDefaultHasServerAllowlist(t *testing.T) {
	c := Default()
	p, ok := c.Provider("openrouter")
	if !ok || len(p.Servers) == 0 {
		t.Fatal("OpenRouter has no default sub-provider allowlist")
	}
}

func TestCustomRouteValidation(t *testing.T) {
	c := Default()
	c.Routing.Routes = []CustomRoute{{Name: "code", Models: []string{"anthropic/claude-haiku-5-5"}}}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	c.Routing.Routes = append(c.Routing.Routes, CustomRoute{Name: "code", Models: nil})
	if err := c.Validate(); err == nil {
		t.Fatal("yinelenen yönlendirme kabul edildi")
	}
	// Türkçe harf ve boşluk artık geçerli.
	c.Routing.Routes = []CustomRoute{{Name: "Kod Yazma", Models: nil}}
	if err := c.Validate(); err != nil {
		t.Fatalf("Türkçe ad reddedildi: %v", err)
	}
	for _, bad := range []string{"", "  ", " a", "a/b", "a\\b", "a:b", "a*b"} {
		c.Routing.Routes = []CustomRoute{{Name: bad, Models: nil}}
		if err := c.Validate(); err == nil {
			t.Fatalf("geçersiz ad kabul edildi: %q", bad)
		}
	}
}

func TestThemeDefaultAndNormalize(t *testing.T) {
	if got := Default().Theme; got != "prizma" {
		t.Fatalf("default theme = %q", got)
	}
	for _, ok := range []string{"sinyal", "sinyal-gece", "prizma", "klasik"} {
		c := Default()
		c.Theme = ok
		c.Normalize()
		if c.Theme != ok {
			t.Fatalf("valid theme %q normalised to %q", ok, c.Theme)
		}
	}
	for _, bad := range []string{"", "neon", "Klasik", "Prizma", "sinyal-gunduz"} {
		c := Default()
		c.Theme = bad
		c.Normalize()
		if c.Theme != "prizma" {
			t.Fatalf("theme %q normalised to %q, want prizma", bad, c.Theme)
		}
	}
	// Eski yapılandırma dosyasında alan yoksa varsayılan gelir.
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	c := Default()
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	delete(m, "theme")
	raw, _ = json.Marshal(m)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, _, err := Load(path, false)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Theme != "prizma" {
		t.Fatalf("legacy config theme = %q", loaded.Theme)
	}
}

func TestUIModeDefaultAndNormalize(t *testing.T) {
	if got := Default().UIMode; got != "basic" {
		t.Fatalf("default ui_mode = %q", got)
	}
	for in, want := range map[string]string{"": "basic", "basic": "basic", "advanced": "advanced", "weird": "basic", "ADVANCED": "basic"} {
		c := Default()
		c.UIMode = in
		c.Normalize()
		if c.UIMode != want {
			t.Fatalf("Normalize(%q) = %q, want %q", in, c.UIMode, want)
		}
	}
	if !ValidUIMode("basic") || !ValidUIMode("advanced") || ValidUIMode("") || ValidUIMode("x") {
		t.Fatal("ValidUIMode wrong")
	}
	// Alanı olmayan eski bir yapılandırma dosyası sade kipte açılır.
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := Default().Save(path); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	delete(m, "ui_mode")
	b, _ = json.Marshal(m)
	_ = os.WriteFile(path, b, 0o600)
	c, _, err := Load(path, false)
	if err != nil {
		t.Fatal(err)
	}
	if c.UIMode != "basic" {
		t.Fatalf("legacy config ui_mode = %q", c.UIMode)
	}
}
