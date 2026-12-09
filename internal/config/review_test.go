package config

import (
	"strings"
	"testing"

	"github.com/tekinaltun/llm-router/internal/core"
)

// Yeniden adlandırma yalnız yönlendirme/kural değil, izin/yasak listesi,
// karşılaştırma modeli ve tarama modelini de taşımalı.
func TestNormalizeModelIDsRenamesAllReferences(t *testing.T) {
	c := Default()
	c.Providers = append(c.Providers, Provider{ID: "custom-x-1", Name: "X", Kind: "custom",
		BaseURL: "https://x.example/v1", AuthStyle: "bearer", SourceURL: "https://x.example", VerifiedAt: VerifiedAt})
	long := "custom-x-1/Vendor/Model-One"
	c.Models = append(c.Models, core.Model{ID: long, ProviderID: "custom-x-1", UpstreamID: "Vendor/Model-One",
		DisplayName: "Model One", ContextWindow: 8192, SourceURL: "https://x.example", VerifiedAt: VerifiedAt})
	c.Routing.AllowModels = []string{long}
	c.Routing.DenyModels = []string{long}
	c.Routing.BaselineModel = long
	c.Freebies.ScanModel = long
	c.Routing.Routes = []CustomRoute{{Name: "r", Models: []string{long}}}
	c.Normalize()
	if _, ok := c.Model(long); ok {
		t.Fatal("long id was not renamed")
	}
	newID := c.Routing.AllowModels[0]
	if strings.Count(newID, "/") != 1 {
		t.Fatalf("unexpected renamed id %q", newID)
	}
	if c.Routing.DenyModels[0] != newID || c.Routing.BaselineModel != newID || c.Freebies.ScanModel != newID || c.Routing.Routes[0].Models[0] != newID {
		t.Fatalf("references not all renamed: deny=%v baseline=%q scan=%q route=%v (want %q)",
			c.Routing.DenyModels, c.Routing.BaselineModel, c.Freebies.ScanModel, c.Routing.Routes[0].Models, newID)
	}
}

// Ollama göçü, silinen modellere işaret eden kural/yönlendirme başvurularını da temizlemeli;
// Validate ham girdide askıda başvuru yüzünden reddetmemeli.
func TestOllamaMigrationCleansRulesAndRoutes(t *testing.T) {
	c := Default()
	var providers []Provider
	for _, p := range c.Providers {
		if p.ID != "lmstudio" {
			providers = append(providers, p)
		}
	}
	c.Providers = append(providers, Provider{ID: "ollama", Name: "Ollama", Kind: "ollama",
		BaseURL: "http://127.0.0.1:11434/v1", AuthStyle: "none", Enabled: true})
	c.Models = append(c.Models, core.Model{ID: "ollama/qwen", ProviderID: "ollama", UpstreamID: "qwen",
		ContextWindow: 32768, SourceURL: "https://ollama.com", VerifiedAt: VerifiedAt})
	fb := c.Routing.Rules[0].Primary
	c.Routing.Rules[0].Fallbacks = append([]string{"ollama/qwen"}, c.Routing.Rules[0].Fallbacks...)
	c.Routing.Rules[1].Primary = "ollama/qwen"
	c.Routing.Rules[1].Fallbacks = []string{fb}
	c.Routing.Routes = []CustomRoute{{Name: "loc", Models: []string{"ollama/qwen", fb}}}
	if err := c.Validate(); err != nil {
		t.Fatalf("Validate rejected a config that Normalize would repair: %v", err)
	}
	c.Normalize()
	for _, r := range c.Routing.Rules {
		if r.Primary == "ollama/qwen" {
			t.Fatalf("rule %s/%s still primary on removed model", r.Task, r.Tier)
		}
		for _, f := range r.Fallbacks {
			if f == "ollama/qwen" {
				t.Fatalf("rule %s/%s still falls back to removed model", r.Task, r.Tier)
			}
		}
	}
	if got := c.Routing.Routes[0].Models; len(got) != 1 || got[0] != fb {
		t.Fatalf("route not cleaned: %v", got)
	}
}

func TestValidateRejectsDuplicateModelAndEmptyQuotaID(t *testing.T) {
	c := Default()
	c.Models = append(c.Models, c.Models[0])
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "duplicate model") {
		t.Fatalf("duplicate model accepted: %v", err)
	}
	c = Default()
	c.Quotas = []Quota{{Name: "q", Group: "other"}}
	if err := c.Validate(); err == nil {
		t.Fatal("empty quota id accepted")
	}
	// Eski yapılandırmadaki boş kimlik Normalize ile doldurulur.
	c.Normalize()
	if c.Quotas[0].ID == "" {
		t.Fatal("legacy quota id not filled")
	}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
}

// Katalogda olmayan modele işaret eden özel yönlendirme girdisi Normalize ile temizlenir.
func TestNormalizePrunesDanglingRouteModels(t *testing.T) {
	c := Default()
	good := c.Models[0].ID
	c.Routing.Routes = []CustomRoute{{Name: "r", Models: []string{"nope/gone", good, good}}}
	if err := c.Validate(); err != nil {
		t.Fatalf("dangling route entry must not make an otherwise valid config invalid: %v", err)
	}
	c.Normalize()
	if got := c.Routing.Routes[0].Models; len(got) != 1 || got[0] != good {
		t.Fatalf("route models = %v", got)
	}
}

func TestModelCheckMinutesRaisedToMinimum(t *testing.T) {
	c := Default()
	for in, want := range map[int]int{0: 0, 1: 15, 14: 15, 15: 15, 60: 60, 5000: 0} {
		c.Features.ModelCheckMinutes = in
		c.Normalize()
		if c.Features.ModelCheckMinutes != want {
			t.Fatalf("minutes %d -> %d, want %d", in, c.Features.ModelCheckMinutes, want)
		}
	}
}
