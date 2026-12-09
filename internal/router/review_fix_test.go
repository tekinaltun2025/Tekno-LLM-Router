package router

import (
	"testing"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
	"github.com/tekinaltun/llm-router/internal/store"
)

func TestIsLocalURL(t *testing.T) {
	yes := []string{"http://localhost:11434/v1", "http://127.0.0.1:1234", "http://[::1]:8080", "http://foo.localhost", "http://192.168.1.5:8000", "http://10.0.0.2"}
	no := []string{"https://localhost.evil.com/v1", "https://evil.com/127.0.0.1", "https://api.openai.com", "https://10.0.0.2.evil.com", "http://8.8.8.8", ""}
	for _, u := range yes {
		if !isLocalURL(u) {
			t.Errorf("%q yerel sayılmalı", u)
		}
	}
	for _, u := range no {
		if isLocalURL(u) {
			t.Errorf("%q yerel sayılmamalı", u)
		}
	}
}

func TestDetectTaskWordBoundary(t *testing.T) {
	mk := func(s string) *core.ChatRequest {
		return &core.ChatRequest{Messages: []core.Message{{Role: "user", Content: []core.Content{{Type: "text", Text: s}}}}}
	}
	if task, _ := detectTask(mk("please improve this function")); task != core.TaskDefault {
		t.Fatalf("improve -> %s", task)
	}
	if task, _ := detectTask(mk("Prove that this holds")); task != core.TaskDeepThinking {
		t.Fatalf("prove -> %s", task)
	}
	if task, _ := detectTask(mk("summarize the text")); task != core.TaskBackground {
		t.Fatalf("summarize -> %s", task)
	}
}

func TestPinnedSessionRespectsHardFilters(t *testing.T) {
	st, err := store.Open(t.TempDir() + "/r.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cfg := config.Default()
	cfg.Features.HealthChecks = false
	const pinned = "anthropic/claude-haiku-5-5"
	m, ok := cfg.Model(pinned)
	if !ok {
		t.Skip("model yok")
	}
	e := New(func() *config.Config { return cfg }, st)
	req := func() *core.ChatRequest {
		r := customRouteRequest("auto")
		r.SessionHint = "s1"
		return r
	}
	if err := st.PutSession(store.Session{Hint: "s1", PersonID: "u", Task: core.TaskDefault, Tier: cfg.Routing.DefaultTier,
		Effort: "medium", Provider: m.ProviderID, Model: pinned}); err != nil {
		t.Fatal(err)
	}
	d, err := e.Decide(Input{Parsed: req(), PersonID: "u"})
	if err != nil || !d.Pinned || d.ModelID != pinned {
		t.Fatalf("pin beklenirdi: %+v %v", d, err)
	}
	cfg.Routing.DenyModels = []string{pinned}
	d, err = e.Decide(Input{Parsed: req(), PersonID: "u"})
	if err == nil && (d.Pinned || d.ModelID == pinned) {
		t.Fatalf("yasaklı model pin ile döndü: %+v", d)
	}
}

func TestQualityRelaxationKeepsDenyList(t *testing.T) {
	cfg := config.Default()
	cfg.Features.HealthChecks = false
	e := New(func() *config.Config { return cfg }, nil)
	m, _ := cfg.Model("anthropic/claude-haiku-5-5")
	cfg.Routing.DenyModels = []string{m.ID}
	rule := config.RouteRule{Primary: m.ID}
	out, _ := e.filterCandidates(cfg, Input{}, customRouteRequest("auto"), rule, core.TierBest, e.Now())
	if len(out) != 0 {
		t.Fatalf("yasaklı model gevşetme yedeğinden döndü")
	}
}
