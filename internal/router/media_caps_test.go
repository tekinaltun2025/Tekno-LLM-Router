package router

import (
	"errors"
	"strings"
	"testing"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
)

func mediaRequest(needs ...string) *core.ChatRequest {
	r := customRouteRequest("yerel")
	r.Needs = needs
	return r
}

func mediaConfig(localCaps []string, route []string) *config.Config {
	cfg := customRouteConfig(route)
	cfg.Providers = append(cfg.Providers, config.Provider{ID: "mag", Name: "Magnitude", Kind: "custom", Enabled: true, OpenAIBaseURL: "http://127.0.0.1:10100/inference/v1"})
	cfg.Models = append(cfg.Models, core.Model{ID: "mag/yerel", ProviderID: "mag", UpstreamID: "yerel", DisplayName: "Yerel", ContextWindow: 32768, MaxOutput: 8192, Capabilities: localCaps, Enabled: true})
	cfg.Routing.Routes = []config.CustomRoute{{Name: "yerel", Models: route}}
	return cfg
}

func TestMissingCapNamesTheMissingMedia(t *testing.T) {
	m := core.Model{Capabilities: []string{core.CapText, core.CapTools}}
	cases := []struct {
		name string
		req  *core.ChatRequest
		want string
	}{
		{"düz metin", mediaRequest(), ""},
		{"ses", mediaRequest(core.CapAudio), core.CapAudio},
		{"video", mediaRequest(core.CapVideo), core.CapVideo},
		{"pdf", mediaRequest(core.CapPDF), core.CapPDF},
		{"uzun bağlam zorlanmaz", mediaRequest(core.CapLong), ""},
	}
	for _, c := range cases {
		if got := missingCap(m, c.req); got != c.want {
			t.Errorf("%s: missingCap=%q, want %q", c.name, got, c.want)
		}
	}
	full := core.Model{Capabilities: []string{core.CapAudio, core.CapVideo, core.CapPDF}}
	if !capsOK(full, mediaRequest(core.CapAudio, core.CapVideo, core.CapPDF)) {
		t.Fatal("tüm yeteneklere sahip model elenmemeli")
	}
}

func TestMediaRequestSkipsModelsWithoutCapabilityAndExplainsWhy(t *testing.T) {
	cfg := mediaConfig([]string{core.CapText, core.CapTools}, []string{"mag/yerel", "google/gemini-4-hydrogen"})
	e := New(func() *config.Config { return cfg }, nil)

	d, err := e.Decide(Input{Parsed: mediaRequest(core.CapAudio), NoPin: true, NoPersist: true})
	if err != nil {
		t.Fatal(err)
	}
	if d.ModelID != "google/gemini-4-hydrogen" {
		t.Fatalf("ses isteği Gemini'ye gitmeli, gelen %s", d.ModelID)
	}
	if !strings.Contains(strings.Join(d.Warnings, " "), "mag/yerel: yetenek uyumsuz (audio gerekli)") {
		t.Fatalf("elenme nedeni uyarıda yok: %v", d.Warnings)
	}
}

func TestMediaRequestWithNoCapableModelIsNoRouteNotSilentFallthrough(t *testing.T) {
	cfg := mediaConfig([]string{core.CapText, core.CapTools}, []string{"mag/yerel"})
	e := New(func() *config.Config { return cfg }, nil)
	for _, need := range core.MediaCaps {
		_, err := e.Decide(Input{Parsed: mediaRequest(need), NoPin: true, NoPersist: true})
		if !errors.Is(err, ErrNoCandidate) || !strings.Contains(err.Error(), need+" gerekli") {
			t.Fatalf("%s: err=%v", need, err)
		}
	}
	// Elle seçilen modelde de neden görünür.
	r := mediaRequest(core.CapVideo)
	r.Model = "mag/yerel"
	_, err := e.Decide(Input{Parsed: r, NoPin: true, NoPersist: true})
	if err == nil || !strings.Contains(err.Error(), "(video)") {
		t.Fatalf("manuel model hatası nedeni söylemeli: %v", err)
	}
}

func TestMediaRequestUsesModelOnceCapabilityIsGranted(t *testing.T) {
	cfg := mediaConfig([]string{core.CapText, core.CapTools, core.CapAudio, core.CapPDF}, []string{"mag/yerel"})
	e := New(func() *config.Config { return cfg }, nil)
	d, err := e.Decide(Input{Parsed: mediaRequest(core.CapAudio, core.CapPDF), NoPin: true, NoPersist: true})
	if err != nil || d.ModelID != "mag/yerel" {
		t.Fatalf("err=%v model=%v", err, d)
	}
}
