package tui

import "testing"

// Hakkında bloğu sunucunun paketini gösterir; eski sunucuda (boş) satır yoktur.
func TestAboutShowsEdition(t *testing.T) {
	api := richAPI()
	api.me.Edition = "desktop-cli"
	hh := newHarness(t, api, 120, 35)
	hh.goTab(tabSettings)
	hh.mustContain("Hakkında", "Paket", "Masaüstü + CLI")

	api = richAPI() // Edition boş: eski sunucu
	hh = newHarness(t, api, 120, 35)
	hh.goTab(tabSettings)
	hh.mustContain("Hakkında", "Sürüm")
	hh.mustNotContain("Paket")
}

// CLI paketinde (tarayıcı yok) paylaşım ipucu tarayıcıya göndermez.
func TestSharingHintWithoutBrowser(t *testing.T) {
	api := richAPI()
	api.me.Edition = "cli"
	hh := newHarness(t, api, 120, 35)
	if got := hh.m.TB("tui_sharing_browser"); got == hh.m.T("tui_sharing_browser") || got == "tui_sharing_browser_cli" {
		t.Fatalf("CLI paketi için ayrı ileti beklenir: %q", got)
	}
	api.me.Edition = "desktop-cli"
	hh = newHarness(t, api, 120, 35)
	if got := hh.m.TB("tui_sharing_browser"); got != hh.m.T("tui_sharing_browser") {
		t.Fatalf("tarayıcılı pakette ileti aynı kalmalı: %q", got)
	}
}
