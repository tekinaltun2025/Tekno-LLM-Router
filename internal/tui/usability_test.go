package tui

import (
	"strings"
	"testing"

	"github.com/tekinaltun/llm-router/internal/cli"
)

// Sağlayıcı anahtarı notu: ekranda görünmez, günlüğe yazılmaz, yönlendiriciye KAYDEDİLİR.
func TestSetKeyNoteSaysItIsSaved(t *testing.T) {
	hh := newHarness(t, richAPI(), 120, 35)
	hh.goTab(tabProviders)
	hh.press("down", "k")
	hh.mustContain("günlüğe yazılmaz", "yönlendiriciye kaydedilir")
	hh.mustNotContain("hiçbir yere")
	hh.press("esc")
	en := cli.NewTranslator("en").T("tui_setkey_note")
	if !strings.Contains(en, "saved to the router") || strings.Contains(en, "anywhere") {
		t.Fatalf("en note: %q", en)
	}
}

// Varsayılan ad yer tutucudur: boşken soluk görünür, yazınca silinir, boş gönderilirse kullanılır.
func TestNewKeyNamePlaceholder(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	hh.goTab(tabKeys)
	hh.press("n")
	hh.mustContain("API 1")
	if v := hh.m.dlg.inputs[0].value(); v != "" {
		t.Fatalf("placeholder must not be part of the value: %q", v)
	}
	hh.typeText("Şükrü")
	hh.mustContain("› Şükrü")
	hh.mustNotContain("API 1")
	if v := hh.m.dlg.inputs[0].value(); v != "Şükrü" {
		t.Fatalf("typed text must replace the default: %q", v)
	}
	// silince yer tutucu geri gelir
	for i := 0; i < 5; i++ {
		hh.press("backspace")
	}
	hh.mustContain("API 1")
	// boş gönderim varsayılanı kullanır
	hh.press("enter")
	if !api.called("CreatePerson:API 1") {
		t.Fatalf("empty submit must use the default: %v", api.calls)
	}
	// düzenlemenin amaç olduğu alanlar önceden dolu kalır (yönlendirme adı, yedek yolu)
	hh.press("esc")
	hh.goTab(tabRouting)
	hh.press("e")
	if hh.m.dlg.inputs[0].value() != "Hızlı Yol" || hh.m.dlg.inputs[0].ph != "" {
		t.Fatalf("rename must stay prefilled: %q", hh.m.dlg.inputs[0].value())
	}
}

// Enter ipucu odaktaki alana göre: çok alanlı formda sonraki alan / gönder, tek alanda tamam.
func TestFormEnterHint(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	hh.goTab(tabSettings)
	hh.press("down", "down", "down", "enter") // parola formu: 3 alan
	hh.mustContain("Enter sonraki alan")
	hh.mustNotContain("Enter gönder")
	hh.press("enter") // ikinci alana geçer, göndermez
	if api.count("ChangePassword") != 0 || hh.m.dlg == nil || hh.m.dlg.focus != 1 {
		t.Fatal("Enter on a non-last field must only move on")
	}
	hh.mustContain("Enter sonraki alan")
	hh.press("tab")
	hh.mustContain("Enter gönder")
	hh.mustNotContain("Enter sonraki alan")
	hh.press("esc")
	// tek alanlı form
	hh.goTab(tabKeys)
	hh.press("n")
	hh.mustContain("Enter tamam")
	hh.mustNotContain("Enter sonraki alan")
	hh.press("esc")
	// İngilizce
	hh.m.tr = cli.NewTranslator("en")
	hh.m.langFixed = true
	hh.goTab(tabSettings)
	hh.press("up", "up", "up", "up", "up", "down", "down", "down", "enter")
	hh.mustContain("Enter next field")
	hh.press("tab", "tab")
	hh.mustContain("Enter submit")
}

// Dar ekranda model adı öncelikli: önce sağlayıcı etiketi, sonra kalite düşer; ad kısaltılmaz.
func TestNarrowModelNamesKeepPriority(t *testing.T) {
	api := richAPI()
	api.provs = append(api.provs[:0:0], pview("or", "OpenRouter", "builtin", true, true, false))
	api.models = []cli.Model{
		mdl("or/claude-sonnet-5-5-batch", "or", "Anthropic: Claude Sonnet 5.5 (batch)", "dengeli", true),
		mdl("or/claude-fable-5-2", "or", "Anthropic: Claude Fable 5.2 (batch)", "en-iyi", true),
		mdl("or/"+strings.Repeat("u", 40), "or", "", "ekonomik", true),
	}
	api.routing.Routing["routes"] = []any{map[string]any{"name": "Yol", "mode": "fallback", "models": []any{
		"or/claude-sonnet-5-5-batch", "or/claude-fable-5-2", "or/" + strings.Repeat("u", 40)}}}
	hh := newHarness(t, api, 80, 24)
	hh.goTab(tabRouting)
	hh.press("enter")
	txt := hh.text()
	for _, want := range []string{"Anthropic: Claude Sonnet 5.5 (batch)", "Anthropic: Claude Fable 5.2 (batch)", "or/" + strings.Repeat("u", 40)} {
		if !strings.Contains(txt, want) {
			t.Fatalf("model name %q was cut at 80 columns:\n%s", want, txt)
		}
	}
	// geniş ekranda ayrıntı (sağlayıcı · kalite) yine görünür
	hh2 := newHarness(t, api, 160, 45)
	hh2.goTab(tabRouting)
	hh2.mustContain("OpenRouter · dengeli")

	// sağlayıcılar sekmesi: 44 karakterlik model kimliği 80 sütunda tam görünür
	api.models = []cli.Model{mdl("or/"+strings.Repeat("k", 41), "or", "x", "dengeli", true)}
	hp := newHarness(t, api, 80, 24)
	hp.goTab(tabProviders)
	hp.mustContain("or/" + strings.Repeat("k", 41))
	// 120 sütunda kalite sütunu geri gelir
	hp2 := newHarness(t, api, 120, 35)
	hp2.goTab(tabProviders)
	hp2.mustContain("dengeli")
}

// Yedek yolu mutlak başlar (çalışma klasörü + varsayılan ad).
func TestBackupDefaultPathIsAbsolute(t *testing.T) {
	hh := newHarness(t, richAPI(), 120, 35)
	hh.m.opt.Cwd = "/home/u/work"
	hh.goTab(tabSettings)
	hh.press("down", "down", "down", "down", "enter")
	v := hh.m.dlg.inputs[0].value()
	if !strings.HasPrefix(v, "/home/u/work/tekno-llm-router-") || !strings.HasSuffix(v, ".json") {
		t.Fatalf("default path: %q", v)
	}
	hh.mustContain("DİKKAT", "/home/u/work/tekno-llm-router-")
}
