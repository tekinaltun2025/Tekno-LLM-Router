package config

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"testing"

	"github.com/tekinaltun/llm-router/internal/core"
)

func TestInferMediaCaps(t *testing.T) {
	cases := []struct {
		name string
		want []string
	}{
		{"Qwen2.5-VL-7B-Instruct", []string{"vision"}},
		{"qwen3-vl-8b", []string{"vision"}},
		{"llava-1.6-mistral-7b", []string{"vision"}},
		{"llama-3.2-11b-vision-instruct", []string{"vision"}},
		{"qwen2.5-omni-7b", []string{"vision", "audio", "video"}},
		{"google/gemini-4-hydrogen", []string{"vision", "audio", "video", "pdf"}},
		{"anthropic/claude-haiku-5-5", []string{"vision", "pdf"}},
		{"openai/gpt-6.2-sol", []string{"vision", "pdf"}},
		{"qwen-audio-3-0-tts-plus", nil}, // TTS ses üretir, ses girdisi okumaz
		{"qwen-audio-3-0-asr-flash", []string{"audio"}},
		{"qwen3-coder-30b", nil},
		{"llama-3.1-8b-instruct", nil},
		{"deepseek-v4.1-flash", nil},
		{"evolution-7b", nil}, // "vl" kelime olarak aranır, "evolution" içindeki harfler sayılmaz
	}
	for _, c := range cases {
		got := InferMediaCaps(c.name)
		g, w := append([]string(nil), got...), append([]string(nil), c.want...)
		sort.Strings(g)
		sort.Strings(w)
		if !reflect.DeepEqual(g, w) && !(len(g) == 0 && len(w) == 0) {
			t.Errorf("%q: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestUnionCapsDoesNotAliasInput(t *testing.T) {
	shared := make([]string, 2, 8) // fazladan kapasite: append paylaşılan diziyi bozabilir
	shared[0], shared[1] = "text", "tools"
	a := UnionCaps(shared, "audio")
	b := UnionCaps(shared, "pdf")
	if a[2] != "audio" || b[2] != "pdf" || len(shared) != 2 {
		t.Fatalf("a=%v b=%v shared=%v", a, b, shared)
	}
	if got := UnionCaps([]string{"text"}, "text", "vision", "vision"); !reflect.DeepEqual(got, []string{"text", "vision"}) {
		t.Fatalf("yinelenen eklendi: %v", got)
	}
}

func capsOf(c *Config, id string) []string {
	m, _ := c.Model(id)
	return m.Capabilities
}

func has(caps []string, c string) bool {
	for _, x := range caps {
		if x == c {
			return true
		}
	}
	return false
}

func TestDefaultCatalogCarriesMediaCaps(t *testing.T) {
	c := Default()
	if c.Version != Version {
		t.Fatalf("Default().Version=%d", c.Version)
	}
	g := capsOf(c, "google/gemini-4-hydrogen")
	for _, k := range []string{"audio", "video", "pdf", "vision"} {
		if !has(g, k) {
			t.Errorf("gemini %s yok: %v", k, g)
		}
	}
	a := capsOf(c, "anthropic/claude-haiku-5-5")
	if !has(a, "pdf") || has(a, "audio") || has(a, "video") {
		t.Errorf("claude: %v", a)
	}
	if q := capsOf(c, "dashscope/qwen4-max"); has(q, "audio") || has(q, "video") || has(q, "pdf") {
		t.Errorf("qwen medya almamalı: %v", q)
	}
	for _, id := range []string{"claudecode/sonnet", "claudecode/opus", "claudecode/haiku"} {
		if cc := capsOf(c, id); has(cc, "vision") || has(cc, "pdf") || has(cc, "audio") {
			t.Errorf("%s yalnız metin kalmalı: %v", id, cc)
		}
	}
	// Katalog dilimleri paylaşılıyordu: biri değişince diğeri etkilenmemeli.
	if has(capsOf(c, "anthropic/claude-haiku-5-5"), "audio") || has(capsOf(c, "openai/gpt-6.2-sol"), "audio") {
		t.Fatal("paylaşılan yetenek dilimi bozuldu")
	}
}

func TestNormalizeMigratesVersion1OnceAndKeepsManualRemoval(t *testing.T) {
	c := Default()
	c.Version = 1
	for i := range c.Models {
		switch c.Models[i].ID {
		case "google/gemini-4-hydrogen":
			c.Models[i].Capabilities = []string{"text", "vision", "tools"} // eski kayıt: medya yok
		}
	}
	c.Models = append(c.Models, core.Model{ID: "mag/qwen-vl", ProviderID: "custom-openai", UpstreamID: "qwen-vl", DisplayName: "Qwen VL",
		Capabilities: []string{"text", "tools"}, Enabled: true, Notes: "Discovered from Magnitude /v1/models."})

	c.Normalize()
	if c.Version != Version || !c.classified {
		t.Fatalf("Version=%d classified=%v", c.Version, c.classified)
	}
	if g := capsOf(c, "google/gemini-4-hydrogen"); !has(g, "audio") || !has(g, "video") || !has(g, "pdf") {
		t.Fatalf("eski gemini kaydı göç etmedi: %v", g)
	}
	if v := capsOf(c, "mag/qwen-vl"); !has(v, "vision") {
		t.Fatalf("keşfedilen -vl modeli vision almadı: %v", v)
	}

	// Kullanıcı yeteneği elle kaldırır; sonraki yüklemede geri gelmemeli.
	for i := range c.Models {
		if c.Models[i].ID == "mag/qwen-vl" {
			c.Models[i].Capabilities = []string{"text", "tools"}
		}
	}
	c.Normalize()
	if v := capsOf(c, "mag/qwen-vl"); has(v, "vision") {
		t.Fatalf("elle kaldırılan yetenek geri geldi: %v", v)
	}
}

func TestLoadPersistsMediaCapsMigration(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	old := Default()
	old.Version = 1
	for i := range old.Models {
		old.Models[i].Capabilities = []string{"text", "tools"}
	}
	if err := old.Save(path); err != nil { // Save de Normalize eder; Version'u elle 1'e geri çekip yaz
		t.Fatal(err)
	}
	b := mustRead(t, path)
	b = replaceVersion(b)
	mustWrite(t, path, b)

	c, _, err := Load(path, false)
	if err != nil {
		t.Fatal(err)
	}
	if g := capsOf(c, "google/gemini-4-hydrogen"); !has(g, "pdf") {
		t.Fatalf("yüklemede göç yok: %v", g)
	}
	again, _, err := Load(path, false)
	if err != nil {
		t.Fatal(err)
	}
	if again.Version != Version {
		t.Fatalf("sürüm kalıcılaşmadı: %d", again.Version)
	}
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func mustWrite(t *testing.T, p string, b []byte) {
	t.Helper()
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func replaceVersion(b []byte) []byte {
	return regexp.MustCompile(`"version":\s*\d+`).ReplaceAll(b, []byte(`"version": 1`))
}
