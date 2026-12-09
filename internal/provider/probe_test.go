package provider

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tekinaltun/llm-router/internal/config"
)

func probeRegistry(t *testing.T, h http.HandlerFunc) *Registry {
	t.Setenv("PROBE_KEY", "k")
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	cfg := &config.Config{Providers: []config.Provider{
		{ID: "p", Name: "P", Kind: "custom", BaseURL: srv.URL + "/v1", OpenAIBaseURL: srv.URL + "/v1", AuthStyle: "bearer", EnvVar: "PROBE_KEY", AllowPrivate: true, Enabled: true},
	}}
	return New(func() *config.Config { return cfg }, nil, nil)
}

func TestProbeModelReadsRealReply(t *testing.T) {
	r := probeRegistry(t, func(w http.ResponseWriter, req *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"12"}}]}`))
	})
	res, err := r.ProbeModel(t.Context(), "p", "m")
	if err != nil || res.Reply != "12" || !res.Correct {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

func TestProbeModelRejectsEmptyAndGarbageButAcceptsThinking(t *testing.T) {
	cases := []struct {
		name, body string
		wantErr    error
		thinking   bool
	}{
		{"empty", `{"choices":[{"finish_reason":"stop","message":{"content":""}}]}`, ErrEmptyReply, false},
		{"html", `<html>login</html>`, ErrBadResponse, false},
		{"nochoices", `{"object":"list"}`, ErrBadResponse, false},
		{"thinking-cut", `{"choices":[{"finish_reason":"length","message":{"content":"","reasoning_content":"let me think"}}]}`, nil, true},
	}
	for _, c := range cases {
		r := probeRegistry(t, func(w http.ResponseWriter, req *http.Request) { _, _ = w.Write([]byte(c.body)) })
		res, err := r.ProbeModel(t.Context(), "p", "m")
		if !errors.Is(err, c.wantErr) {
			t.Fatalf("%s: err=%v want %v", c.name, err, c.wantErr)
		}
		if c.wantErr == nil && res.Thinking != c.thinking {
			t.Fatalf("%s: thinking=%v", c.name, res.Thinking)
		}
	}
}

func TestProbeModelRetriesWithMaxCompletionTokens(t *testing.T) {
	calls := 0
	r := probeRegistry(t, func(w http.ResponseWriter, req *http.Request) {
		calls++
		b := make([]byte, 512)
		n, _ := req.Body.Read(b)
		if strings.Contains(string(b[:n]), `"max_tokens"`) {
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":{"message":"use max_completion_tokens instead"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"12"}}]}`))
	})
	if res, err := r.ProbeModel(t.Context(), "p", "o1"); err != nil || !res.Correct || calls != 2 {
		t.Fatalf("res=%+v err=%v calls=%d", res, err, calls)
	}
}
