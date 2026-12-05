package router

import (
	"testing"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
)

func customRouteRequest(model string) *core.ChatRequest {
	return &core.ChatRequest{
		Format:    core.FormatOpenAI,
		Model:     model,
		Messages:  []core.Message{{Role: "user", Content: []core.Content{{Type: "text", Text: "merhaba"}}}},
		EstTokens: 100,
	}
}

func customRouteConfig(models []string) *config.Config {
	cfg := config.Default()
	cfg.Features.HealthChecks = false
	cfg.Routing.Routes = []config.CustomRoute{{Name: "code", Models: models}}
	return cfg
}

func TestCustomRouteUsesListedOrderAndIsStrict(t *testing.T) {
	cfg := customRouteConfig([]string{"anthropic/claude-haiku-5-5"})
	e := New(func() *config.Config { return cfg }, nil)

	d, err := e.Decide(Input{Parsed: customRouteRequest("code"), NoPin: true, NoPersist: true})
	if err != nil {
		t.Fatal(err)
	}
	if d.ModelID != "anthropic/claude-haiku-5-5" {
		t.Fatalf("seçilen model %s", d.ModelID)
	}
	if len(d.Candidates) != 1 {
		t.Fatalf("strict liste ihlali: %d aday", len(d.Candidates))
	}
	if d.Rule != "custom_route:code" {
		t.Fatalf("rule = %s", d.Rule)
	}
}

func TestCustomRouteSkipsDisabledModelInOrder(t *testing.T) {
	cfg := customRouteConfig([]string{"anthropic/claude-haiku-5-5", "openai/gpt-6.2-sol"})
	for i := range cfg.Models {
		if cfg.Models[i].ID == "anthropic/claude-haiku-5-5" {
			cfg.Models[i].Enabled = false
		}
	}
	e := New(func() *config.Config { return cfg }, nil)

	d, err := e.Decide(Input{Parsed: customRouteRequest("code"), NoPin: true, NoPersist: true})
	if err != nil {
		t.Fatal(err)
	}
	if d.ModelID != "openai/gpt-6.2-sol" {
		t.Fatalf("beklenen yedek model, gelen %s", d.ModelID)
	}
	if len(d.Candidates) != 1 {
		t.Fatalf("aday sayısı %d", len(d.Candidates))
	}
}
