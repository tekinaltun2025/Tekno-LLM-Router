package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/tekinaltun/llm-router/internal/cli"
	"github.com/tekinaltun/llm-router/internal/quota"
)

func quotaReport() cli.QuotaReport {
	num := func(v float64) *float64 { return &v }
	free := 27
	at := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	return cli.QuotaReport{
		Auto: cli.QuotaAuto{IntervalMinutes: 10, LastRun: at.Format(time.RFC3339)},
		Providers: []cli.ProviderQuota{
			{ID: "openrouter", Name: "OpenRouter", Status: "ok", Source: "api", FetchedAt: at.Format(time.RFC3339),
				States:     map[string]quota.State{"free": quota.OK, "credit": quota.Empty},
				Windows:    []quota.Window{{Key: "balance", Scope: "credit", Remaining: num(0), Limit: num(10), UsedPercent: num(100), Unit: "usd", ResetsAt: &at}},
				FreeModels: &free},
			{ID: "mistral", Name: "Çok Uzun Sağlayıcı Adı İğdır Şeker Ürünleri A.Ş.", Status: "unsupported", Source: "measured",
				Note: strings.Repeat("uzun not ", 20), RequestsDay: 7, TokensDay: 1500},
		},
	}
}

func TestQuotaTab(t *testing.T) {
	api := richAPI()
	api.quota = quotaReport()
	hh := newHarness(t, api, 120, 35)
	hh.press("7")
	if hh.m.tab != tabQuota {
		t.Fatalf("tab %d", hh.m.tab)
	}
	hh.mustContain("Kota", "10 dakikada bir", "OpenRouter", "ücretsiz uygun · kredi bitti", "27", "bakiye", "$0 / $10.00", "100%",
		"desteklenmiyor", "bugün: 7 istek, 1.5k token", "ücretsiz model: 27", "ücretsiz model: -")
	if !api.called("Quotas:false") || api.count("Quotas:true") != 0 {
		t.Fatalf("opening the tab must not force a poll: %v", api.calls)
	}
	if m, _ := hh.m.quotaPoll(); m.inflight != 0 {
		t.Fatal("a forced poll must not hold back the other tabs' refreshes")
	}
	api.reset()
	hh.press("r")
	if !api.called("Quotas:true") || api.count("Quotas") != 1 {
		t.Fatalf("r must force one poll: %v", api.calls)
	}
	if hh.m.quota.busy || hh.m.inflight != 0 {
		t.Fatalf("busy=%v inflight=%d after refresh", hh.m.quota.busy, hh.m.inflight)
	}
	// her istek olayında dış kaynaklar sorgulanmasın
	api.reset()
	for _, typ := range []string{"request", "health", "people"} {
		hh.send(eventMsg{typ: typ})
	}
	if api.count("Quotas") != 0 {
		t.Fatalf("events must not fetch quotas: %v", api.calls)
	}
	hh.send(eventMsg{typ: "config"})
	if !api.called("Quotas:false") {
		t.Fatalf("a config change refreshes the view: %v", api.calls)
	}
	hh.press("?")
	hh.mustContain("1-7", cli.NewTranslator("tr").T("tui_help_quota_r"))
	hh.press("esc", "tab")
	if hh.m.tab != tabDash {
		t.Fatalf("tab after quota must wrap to the dashboard: %d", hh.m.tab)
	}
}

func TestQuotaTabNarrowAndScroll(t *testing.T) {
	api := richAPI()
	api.quota = quotaReport()
	for i := 0; i < 30; i++ {
		p := api.quota.Providers[0]
		p.Name = "Sağlayıcı " + strings.Repeat("x", i%5)
		api.quota.Providers = append(api.quota.Providers, p)
	}
	for _, lang := range []string{"tr", "en"} {
		hh := newHarness(t, api, 80, 24)
		hh.m.tr, hh.m.langFixed = cli.NewTranslator(lang), true
		hh.goTab(tabRouting)
		hh.press("o") // kirli taslak sekme başlığını uzatır
		hh.press("7")
		if hh.m.dlg != nil {
			hh.press("s") // taslağı kaydet
		}
		hh.goTab(tabRouting)
		hh.press("o")
		if !hh.m.routingDirty() {
			t.Fatal("the routing draft must be dirty for this check")
		}
		checkFrame(t, lang+" dirty tab bar", hh.m, 80, 24)
		m := hh.m
		m.tab = tabQuota
		checkFrame(t, lang+" quota", m, 80, 24)
		// tıklama alanları sekme çubuğuyla aynı olmalı ve ekrana sığmalı
		if sp := m.tabSpans(); sp[numTabs-1][1] > 80 {
			t.Fatalf("last tab ends at %d", sp[numTabs-1][1])
		}
		hh.m = m
		top := hh.text()
		hh.press("pgdown")
		if hh.text() == top {
			t.Fatal("pgdown must scroll")
		}
		hh.press("end")
		checkFrame(t, lang+" quota end", hh.m, 80, 24)
		hh.press("home")
		if hh.text() != top {
			t.Fatal("home must return to the top")
		}
	}
}

func TestQuotaTabOldServer(t *testing.T) {
	api := richAPI()
	api.errs["Quotas"] = cli.ErrNoQuota
	hh := newHarness(t, api, 80, 24)
	hh.press("7")
	hh.mustContain("Sunucu bu sürümde kota bildirmiyor")
	hh.press("r")
	hh.mustContain("Sunucu bu sürümde kota bildirmiyor")
	if hh.m.quota.busy || hh.m.inflight != 0 || hh.m.fl.text != "" {
		t.Fatalf("busy=%v inflight=%d flash=%q", hh.m.quota.busy, hh.m.inflight, hh.m.fl.text)
	}
}

func TestQuotaPollError(t *testing.T) {
	api := richAPI()
	api.quota = quotaReport()
	hh := newHarness(t, api, 80, 24)
	hh.press("7")
	api.errs["Quotas"] = &cli.ConnError{}
	hh.press("r")
	if hh.m.quota.busy || hh.m.connected || hh.m.inflight != 0 {
		t.Fatalf("busy=%v connected=%v inflight=%d", hh.m.quota.busy, hh.m.connected, hh.m.inflight)
	}
	hh.mustContain("OpenRouter") // eldeki veri silinmez
	delete(api.errs, "Quotas")
	hh.press("r")
	if !hh.m.connected {
		t.Fatal("a successful poll must restore the connection state")
	}
}

func TestQuotaTabTinyTerminal(t *testing.T) {
	for _, loadErr := range []error{nil, cli.ErrNoQuota} {
		api := richAPI()
		api.quota = quotaReport()
		api.errs["Quotas"] = loadErr
		hh := newHarness(t, api, 80, 24)
		hh.press("7")
		for _, size := range [][2]int{{1, 1}, {0, 0}, {80, 24}} {
			hh.send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			_ = hh.text()
		}
		hh.mustContain("Kota")
	}
}

func TestQuotaTabRound2(t *testing.T) {
	api := richAPI()
	api.quota = cli.QuotaReport{Providers: []cli.ProviderQuota{
		{ID: "b", Name: "Beta", Status: "ok", States: map[string]quota.State{"subscription": quota.Empty, "credit": quota.Empty}},
		{ID: "c", Name: "Gamma", Status: "pending", States: map[string]quota.State{}},
	}}
	hh := newHarness(t, api, 80, 24)
	hh.press("7")
	hh.mustContain("ücretli bitti", "sona alındı", "sorgulanacak")
	if strings.Contains(hh.text(), "bilinmiyor") {
		t.Fatalf("absent classes must not show as unknown:\n%s", hh.text())
	}
}

// Giriş komutu en dar ekranda da bölünmez; kopyalanınca çalışmalı.
func TestQuotaTabKeepsLoginCommandWhole(t *testing.T) {
	const cmd = "bl auth login --oauth --console-site international"
	api := richAPI()
	api.quota = quotaReport()
	api.quota.Providers = []cli.ProviderQuota{{ID: "tp", Name: "Alibaba Cloud", Status: "login", Source: "api",
		Note: "Bailian CLI'de konsol girişi yapılmamış: " + cmd}}
	hh := newHarness(t, api, 80, 24)
	hh.press("7")
	hh.mustContain(cmd)
}
