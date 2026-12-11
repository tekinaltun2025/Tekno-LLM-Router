package tui

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/tekinaltun/llm-router/internal/cli"
)

// Kaynakta T("sabit_anahtar") ile kullanılan her anahtar iki dilde de tanımlı olmalı
// (Translator eksik anahtarda anahtarın kendisini döndürür).
func TestAllUsedKeysTranslated(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	re := regexp.MustCompile(`\.T\("([a-z0-9_]+)"`)
	keys := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, _ := os.ReadFile(f)
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			if !strings.HasSuffix(m[1], "_") { // "metric_"+tür gibi dinamik önekler aşağıda açılır
				keys[m[1]] = true
			}
		}
	}
	// dinamik anahtarlar
	for _, k := range tabKeysI18n {
		keys[k] = true
	}
	for _, mode := range routeModes {
		keys["tui_mode_"+mode] = true
	}
	for _, k := range dashKinds {
		keys["metric_"+k] = true
	}
	for _, k := range []string{"tui_tier_ekonomik", "tui_tier_dengeli", "tui_tier_en_iyi",
		"tui_login_cache", "tui_login_token", "tui_login_env", "tui_login_prompt"} {
		keys[k] = true
	}
	if len(keys) < 150 {
		t.Fatalf("suspiciously few keys: %d", len(keys))
	}
	for _, lang := range []string{"tr", "en"} {
		tr := cli.NewTranslator(lang)
		for k := range keys {
			if tr.T(k) == k && k != "expired" && k != "estimated" { // İngilizce karşılığı anahtarla aynı
				t.Errorf("%s: key %q is not translated", lang, k)
			}
		}
	}
}

// Türkçe başlıklar doğru harflerle yazılmış olmalı.
func TestTurkishTextHasDiacritics(t *testing.T) {
	tr := cli.NewTranslator("tr")
	for key, want := range map[string]string{"tui_tab_providers": "Sağlayıcılar", "tui_tab_routing": "Yönlendirme",
		"tui_tab_requests": "İstekler", "tui_tab_settings": "Ayarlar", "tui_tab_keys": "Anahtarlar"} {
		if tr.T(key) != want {
			t.Errorf("%s = %q, want %q", key, tr.T(key), want)
		}
	}
}
