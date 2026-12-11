package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/tekinaltun/llm-router/internal/cli"
	"github.com/tekinaltun/llm-router/internal/cli/chart"
)

var sizes = [][2]int{{80, 24}, {120, 35}, {160, 45}}

// checkFrame: satır sayısı ≤ yükseklik, hiçbir satır genişlikten uzun değil; sekme çubuğu
// ve ipucu satırı var. Genişlik hem ansi (çizici) hem chart ile ölçülür.
func checkFrame(t *testing.T, what string, m Model, w, h int) {
	t.Helper()
	m.w, m.h = w, h
	ls := m.Lines()
	if len(ls) > h {
		t.Fatalf("%s %dx%d: %d lines > height", what, w, h, len(ls))
	}
	frame := m.Frame()
	if n := strings.Count(frame, "\n") + 1; n > h {
		t.Fatalf("%s %dx%d: frame has %d lines", what, w, h, n)
	}
	for i, l := range ls {
		if x := ansi.StringWidth(l); x > w {
			t.Fatalf("%s %dx%d: line %d is %d wide: %q", what, w, h, i, x, ansi.Strip(l))
		}
		if x := chart.Width(l); x > w {
			t.Fatalf("%s %dx%d: line %d is %d wide (chart): %q", what, w, h, i, x, ansi.Strip(l))
		}
		if strings.ContainsAny(ansi.Strip(l), "\n\r") {
			t.Fatalf("%s %dx%d: line %d contains a newline", what, w, h, i)
		}
	}
	plainLines := make([]string, len(ls))
	for i, l := range ls {
		plainLines[i] = ansi.Strip(l)
	}
	tabs := plainLines[1]
	for tb := tab(0); tb < numTabs; tb++ {
		if !strings.Contains(tabs, m.T(tabKeysI18n[tb])) {
			t.Fatalf("%s %dx%d: tab bar lacks %q: %q", what, w, h, m.T(tabKeysI18n[tb]), tabs)
		}
	}
	want := "q "
	if m.dlg != nil {
		want = "Esc"
	}
	if !strings.Contains(plainLines[h-2], want) {
		t.Fatalf("%s %dx%d: hint line missing %q: %q", what, w, h, want, plainLines[h-2])
	}
}

func loaded(t *testing.T, api *fakeAPI, w, h int) *harness {
	hh := newHarness(t, api, w, h)
	// her sekmenin verisini yükle
	for tb := tab(0); tb < numTabs; tb++ {
		hh.goTab(tb)
	}
	hh.goTab(tabDash)
	return hh
}

func TestLayoutAllTabs(t *testing.T) {
	for name, mk := range map[string]func() *fakeAPI{"empty": emptyAPI, "rich": richAPI} {
		for _, sz := range sizes {
			hh := loaded(t, mk(), sz[0], sz[1])
			for tb := tab(0); tb < numTabs; tb++ {
				hh.goTab(tb)
				checkFrame(t, fmt.Sprintf("%s tab %d", name, tb), hh.m, sz[0], sz[1])
				// listeleri biraz gezdir: kaydırma sonrası da taşma olmamalı
				hh.press("down", "down", "pgdown", "pgdown", "end")
				checkFrame(t, fmt.Sprintf("%s tab %d scrolled", name, tb), hh.m, sz[0], sz[1])
				hh.press("home")
			}
		}
	}
}

func TestLayoutEnglishToo(t *testing.T) {
	api := richAPI()
	api.me.Language = "en"
	api.ov.Language = "en"
	hh := newHarness(t, api, 80, 24)
	hh.m.tr = cli.NewTranslator("en")
	hh.m.langFixed = true
	for tb := tab(0); tb < numTabs; tb++ {
		hh.goTab(tb)
		checkFrame(t, fmt.Sprintf("en tab %d", tb), hh.m, 80, 24)
	}
}

// dialogs: her pencere türü, her sekmenin yardımı dahil.
func dialogCases(m Model) map[string]*dialog {
	long := strings.Repeat("çok uzun bir sağlayıcı hata metni şeker ığdır ", 20)
	cases := map[string]*dialog{
		"confirm":  m.confirmDialog("Şirket İçi Çok Uzun Anahtar Adı", m.T("confirm_key_delete", "Şirket İçi Çok Uzun Anahtar Adı"), nil),
		"info":     m.infoDialog("Bilgi", strings.Split(long+"\n"+long+"\n"+long, "\n")),
		"keydlg":   m.keyDialog("Anahtar", m.T("tui_key_shown_once"), "tk-"+strings.Repeat("abcdef0123456789", 6)),
		"master":   m.masterDialog("tk-master-" + strings.Repeat("0123456789", 6)),
		"form":     m.formDialog("Yeni anahtar", m.T("tui_key_new_note"), []string{"Ad"}, nil, []string{strings.Repeat("ş", 80)}, nil),
		"password": m.passwordDialog("not"),
		"provkey":  m.formDialog(m.T("tui_setkey_title", "Çok Uzun Sağlayıcı Adı"), m.T("tui_setkey_note"), []string{"Anahtar"}, []bool{true}, []string{strings.Repeat("x", 120)}, nil),
		"leave":    m.leaveDialog(nil, true),
		"reqdlg":   m.requestDialog(richAPI().detail),
		"picker":   m.pickerDialog("Modeli ekle", m.modelCandidates(nil), "yok", nil),
		"help":     m.helpDialog(),
	}
	cases["picker-empty"] = m.pickerDialog("Modeli ekle", nil, "yok", nil)
	return cases
}

func TestLayoutDialogs(t *testing.T) {
	for name, mk := range map[string]func() *fakeAPI{"empty": emptyAPI, "rich": richAPI} {
		for _, sz := range sizes {
			hh := loaded(t, mk(), sz[0], sz[1])
			for tb := tab(0); tb < numTabs; tb++ {
				hh.goTab(tb)
				base := hh.m
				for dn, d := range dialogCases(base) {
					m := base
					m.dlg = d
					checkFrame(t, fmt.Sprintf("%s tab%d dialog %s", name, tb, dn), m, sz[0], sz[1])
					// pencerede gezin: kaydırma tuşları taşırmamalı
					for _, k := range []tea.KeyPressMsg{{Code: tea.KeyDown}, {Code: tea.KeyPgDown}, {Code: tea.KeyEnd}} {
						m, _ = m.update(k)
						if m.dlg != nil {
							checkFrame(t, fmt.Sprintf("%s tab%d dialog %s after key", name, tb, dn), m, sz[0], sz[1])
						}
					}
				}
			}
		}
	}
}

func TestTooSmallNotice(t *testing.T) {
	hh := loaded(t, richAPI(), 79, 24)
	txt := hh.text()
	if !strings.Contains(txt, "çok küçük") || !strings.Contains(txt, "80×24") {
		t.Fatalf("no too-small notice at 79x24:\n%s", txt)
	}
	for _, sz := range [][2]int{{79, 24}, {80, 23}, {40, 10}, {20, 3}, {1, 1}, {0, 0}} {
		m := hh.m
		m.w, m.h = sz[0], sz[1]
		ls := m.Lines()
		if sz[1] > 0 && len(ls) != sz[1] {
			t.Fatalf("%v: %d lines", sz, len(ls))
		}
		for _, l := range ls {
			if ansi.StringWidth(l) > max(sz[0], 0) && sz[0] > 0 {
				t.Fatalf("%v: wide line %q", sz, l)
			}
		}
	}
	// q yine de çıkar
	hh.press("q")
	if !hh.quit {
		t.Fatal("q must quit even when the terminal is too small")
	}
	// yeniden büyütünce normal ekran
	hh2 := loaded(t, richAPI(), 79, 24)
	hh2.send(tea.WindowSizeMsg{Width: 120, Height: 35})
	hh2.mustContain("Pano", "Anahtarlar")
	hh2.mustNotContain("çok küçük")
}

// NO_COLOR: hiç renk dizisi yok, ama seçili satır yine ters renkle işaretli.
func TestNoColorKeepsAttributesOnly(t *testing.T) {
	hh := loaded(t, richAPI(), 120, 35)
	hh.goTab(tabKeys)
	frame := hh.m.Frame()
	for _, bad := range []string{"\x1b[31m", "\x1b[32m", "\x1b[33m", "\x1b[36m", "\x1b[1;36m"} {
		if strings.Contains(frame, bad) {
			t.Fatalf("color sequence %q present without color", bad)
		}
	}
	if !strings.Contains(frame, "\x1b[7m") {
		t.Fatal("selected row must stay reverse-video without color")
	}
	if !strings.Contains(ansi.Strip(frame), "▸ ") {
		t.Fatal("selected row marker missing")
	}
	hh.m.st = sty{color: true}
	if !strings.Contains(hh.m.Frame(), "\x1b[3") {
		t.Fatal("color mode must emit colors")
	}
}
