package provider

import (
	"net/http"
	"testing"
)

func TestSnapshotAnthropicAndOpenAI(t *testing.T) {
	h := http.Header{}
	h.Set("anthropic-ratelimit-requests-limit", "100")
	h.Set("anthropic-ratelimit-requests-remaining", "42")
	h.Set("anthropic-ratelimit-tokens-remaining", "9999")
	s, ok := SnapshotFromHeaders(h)
	if !ok || s.RequestsRemaining != 42 || s.TokensRemaining != 9999 {
		t.Fatalf("%+v ok=%v", s, ok)
	}
	h2 := http.Header{}
	h2.Set("x-ratelimit-limit-requests", "60")
	h2.Set("x-ratelimit-remaining-requests", "7")
	s2, ok := SnapshotFromHeaders(h2)
	if !ok || s2.RequestsLimit != 60 || s2.RequestsRemaining != 7 {
		t.Fatalf("%+v ok=%v", s2, ok)
	}
	if _, ok := SnapshotFromHeaders(http.Header{}); ok {
		t.Fatal("empty headers reported a snapshot")
	}
}
