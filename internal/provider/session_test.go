package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
)

func TestApplySessionHeader(t *testing.T) {
	const cc, other = "https://api.commandcode.ai/v1/chat/completions", "https://api.example.com/v1/chat/completions"
	apply := func(url, field, preset, key, name string) string {
		req, _ := http.NewRequest("POST", url, nil)
		if preset != "" {
			req.Header.Set(name, preset)
		}
		ApplySessionHeader(req, config.Provider{SessionHeader: field}, key)
		return req.Header.Get(name)
	}
	if v := apply(cc, "X-Conv", "", "abc", "X-Conv"); v != "abc" {
		t.Fatalf("açık alan: %q", v)
	}
	if v := apply(cc, "", "", "abc", "CommandCode-Session-Id"); v != "abc" {
		t.Fatalf("commandcode varsayılanı: %q", v)
	}
	if v := apply(other, "", "", "abc", "CommandCode-Session-Id"); v != "" {
		t.Fatalf("başka sağlayıcıya başlık gitti: %q", v)
	}
	if v := apply(cc, "X-Conv", "sabit", "abc", "X-Conv"); v != "sabit" {
		t.Fatalf("ExtraHeaders değeri ezildi: %q", v)
	}
	a, b := apply(cc, "", "", "", "CommandCode-Session-Id"), apply(cc, "", "", "", "CommandCode-Session-Id")
	if len(a) != 36 || a == b {
		t.Fatalf("anahtarsız değer rastgele değil: %q %q", a, b)
	}
	for _, key := range []string{"oturum-ş", "a\nb", strings.Repeat("x", 257)} {
		if v := apply(cc, "X-Conv", "", key, "X-Conv"); len(v) != 34 || !strings.HasPrefix(v, "h-") {
			t.Fatalf("%q özetlenmedi: %q", key, v)
		}
	}
}

// Sınama istekleri de başlığı taşımalı; yoksa sağlayıcı bağlantı testini reddeder.
func TestProbesSendSessionHeader(t *testing.T) {
	t.Setenv("PROBE_KEY", "k")
	missing := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Conv") == "" {
			missing++
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"m"}],"choices":[{"message":{"content":"4"}}]}`))
	}))
	defer ts.Close()
	p := config.Provider{ID: "p", Kind: "custom", BaseURL: ts.URL + "/v1", OpenAIBaseURL: ts.URL + "/v1",
		AuthStyle: "bearer", EnvVar: "PROBE_KEY", Enabled: true, AllowPrivate: true, SessionHeader: "X-Conv"}
	cfg := &config.Config{Providers: []config.Provider{p}}
	r := New(func() *config.Config { return cfg }, nil, nil)
	if _, err := r.TestConnectionWith(context.Background(), p); err != nil { // /models
		t.Fatal(err)
	}
	cfg.Models = []core.Model{{ID: "p/m", ProviderID: "p", UpstreamID: "m"}}
	if _, err := r.TestConnectionWith(context.Background(), p); err != nil { // sohbet
		t.Fatal(err)
	}
	if _, err := r.ProbeModel(context.Background(), "p", "m"); err != nil {
		t.Fatal(err)
	}
	if missing != 0 {
		t.Fatalf("%d istek başlıksız gitti", missing)
	}
}
