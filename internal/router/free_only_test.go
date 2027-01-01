package router

import (
	"errors"
	"strings"
	"testing"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
)

func freeOnly(models ...string) config.CustomRoute {
	return config.CustomRoute{Name: "b", Models: models, FreeOnly: true}
}

func TestFreeOnlyKeepsFreeAndLocal(t *testing.T) {
	list := []string{"cr1/a", "sub1/a", "free1/a", "local/a", "cr3/a"}
	e, cfg, _ := balancedEngine(t, freeOnly(list...))
	wantIDs(t, decide(t, e, Input{Parsed: customRouteRequest("b")}), "free1/a", "local/a")
	// Kapalıyken hiçbir şey değişmez.
	cfg.Routing.Routes[0].FreeOnly = false
	wantIDs(t, decide(t, e, Input{Parsed: customRouteRequest("b")}), list...)
}

// Canlı ücretsiz listeden düşen model, adı ve fiyatı ne derse desin elenir.
func TestFreeOnlyFollowsLiveFreeList(t *testing.T) {
	e, _, _ := balancedEngine(t, freeOnly("free1/a", "free2/a"))
	e.Quota = &fakeQuota{free: map[string][]string{"free1": {"baska"}, "free2": {"free2/a"}}}
	wantIDs(t, decide(t, e, Input{Parsed: customRouteRequest("b")}), "free2/a")
}

func TestFreeOnlyNeverFallsBackToPaid(t *testing.T) {
	e, _, _ := balancedEngine(t, freeOnly("cr1/a", "sub1/a"))
	_, err := e.Decide(Input{Parsed: customRouteRequest("b")})
	var nc *NoCandidateError
	if !errors.As(err, &nc) {
		t.Fatalf("hata bekleniyordu: %v", err)
	}
	if got := FormatCounts(ReasonCounts(nc.Rejected)); got != "2 ücretli (yalnız ücretsiz)" {
		t.Fatalf("özet %q", got)
	}
}

// Küçük arka plan isteği, "yalnız ücretsiz" yönlendirmeden ücretli arka plan listesine sapamaz.
func TestFreeOnlyAppliesToBackgroundRoute(t *testing.T) {
	e, cfg, _ := balancedEngine(t, freeOnly("free1/a"), config.CustomRoute{Name: "bg", Models: []string{"cr1/a", "free2/a"}})
	cfg.Routing.BackgroundRoute = "bg"
	req := func() Input {
		p := customRouteRequest("b")
		p.TaskHint = core.TaskBackground
		return Input{Parsed: p}
	}
	wantIDs(t, decide(t, e, req()), "free2/a")
	cfg.Routing.Routes[1].Models = []string{"cr1/a"}
	d := decide(t, e, req())
	wantIDs(t, d, "free1/a")
	if strings.Contains(strings.Join(d.Warnings, "|"), "arka plan işi") {
		t.Fatalf("arka plan uyarısı kalmamalı: %v", d.Warnings)
	}
}

// Adı verilen model kullanıcının seçimidir; arkasındaki yedek listesi yine süzülür.
func TestFreeOnlyFallbackTail(t *testing.T) {
	e, cfg, _ := balancedEngine(t, freeOnly("cr2/a", "free1/a"))
	cfg.Routing.ExplicitFallbackRoute = "b"
	wantIDs(t, decide(t, e, Input{Parsed: customRouteRequest("cr1/a")}), "cr1/a", "free1/a")
}

// Ücret türü boş ve fiyatı bilinmeyen model paralı olabilir; bu seçenek onu da atlar.
func TestFreeOnlySkipsUnknownPrice(t *testing.T) {
	e, cfg, _ := balancedEngine(t, freeOnly("free1/a", "free2/a"))
	e.Quota = &fakeQuota{}
	for i := range cfg.Providers {
		if cfg.Providers[i].ID == "free2" {
			cfg.Providers[i].Billing = "free"
		}
	}
	wantIDs(t, decide(t, e, Input{Parsed: customRouteRequest("b")}), "free2/a")
}

// "/free" ile biten yönlendirici model, kredili sağlayıcıda da liste gelmeden önce ve
// listede ücretsiz görünürken kalır.
func TestFreeOnlyKeepsAutoFreeOnCredit(t *testing.T) {
	e, cfg, _ := balancedEngine(t, freeOnly("cr1/a"))
	cfg.Models = append(cfg.Models, core.Model{ID: "cr1/auto-free", ProviderID: "cr1", UpstreamID: "auto/free", DisplayName: "auto", Enabled: true})
	for i := range cfg.Providers {
		if cfg.Providers[i].ID == "cr1" {
			cfg.Providers[i].Billing = "credit"
		}
	}
	cfg.Routing.Routes[0].Models = []string{"cr1/a", "cr1/auto-free"}
	for _, q := range []*fakeQuota{{}, {free: map[string][]string{"cr1": {"auto/free"}}}} {
		e.Quota = q
		wantIDs(t, decide(t, e, Input{Parsed: customRouteRequest("b")}), "cr1/auto-free")
	}
}

// Yerel/LAN adresinde olsa da "kredili" ya da "abonelik" diye işaretlenen sağlayıcı para harcar.
func TestFreeOnlySkipsPaidBillingOnLocalAddress(t *testing.T) {
	e, cfg, _ := balancedEngine(t, freeOnly("local/a", "free1/a"))
	for _, billing := range []string{"credit", "subscription"} {
		for i := range cfg.Providers {
			if cfg.Providers[i].ID == "local" {
				cfg.Providers[i].Billing = billing
			}
		}
		wantIDs(t, decide(t, e, Input{Parsed: customRouteRequest("b")}), "free1/a")
	}
	// Eski abonelik işareti de sayılır (ücret türü boş).
	for i := range cfg.Providers {
		if cfg.Providers[i].ID == "local" {
			cfg.Providers[i].Billing, cfg.Providers[i].Subscription = "", true
		}
	}
	wantIDs(t, decide(t, e, Input{Parsed: customRouteRequest("b")}), "free1/a")
}
