package provider

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type RateSnapshot struct {
	Source             string `json:"source"`
	RequestsLimit      int64  `json:"requests_limit,omitempty"`
	RequestsRemaining  int64  `json:"requests_remaining,omitempty"`
	RequestsReset      string `json:"requests_reset,omitempty"`
	TokensLimit        int64  `json:"tokens_limit,omitempty"`
	TokensRemaining    int64  `json:"tokens_remaining,omitempty"`
	TokensReset        string `json:"tokens_reset,omitempty"`
	InputTokensLimit   int64  `json:"input_tokens_limit,omitempty"`
	InputTokensRemain  int64  `json:"input_tokens_remaining,omitempty"`
	OutputTokensLimit  int64  `json:"output_tokens_limit,omitempty"`
	OutputTokensRemain int64  `json:"output_tokens_remaining,omitempty"`
	RetryAfter         string `json:"retry_after,omitempty"`
	UpdatedAt          string `json:"updated_at"`
}

func num(h http.Header, names ...string) int64 {
	for _, n := range names {
		if v := strings.TrimSpace(h.Get(n)); v != "" {
			if x, err := strconv.ParseInt(v, 10, 64); err == nil {
				return x
			}
		}
	}
	return 0
}

func first(h http.Header, names ...string) string {
	for _, n := range names {
		if v := strings.TrimSpace(h.Get(n)); v != "" {
			return v
		}
	}
	return ""
}

// SnapshotFromHeaders normalises Anthropic and OpenAI-style rate-limit
// headers. Providers that do not publish limits simply produce an empty
// snapshot and the UI falls back to manually configured limits.
func SnapshotFromHeaders(h http.Header) (RateSnapshot, bool) {
	s := RateSnapshot{UpdatedAt: time.Now().UTC().Format(time.RFC3339)}
	s.RequestsLimit = num(h, "anthropic-ratelimit-requests-limit", "x-ratelimit-limit-requests")
	s.RequestsRemaining = num(h, "anthropic-ratelimit-requests-remaining", "x-ratelimit-remaining-requests")
	s.RequestsReset = first(h, "anthropic-ratelimit-requests-reset", "x-ratelimit-reset-requests")
	s.TokensLimit = num(h, "anthropic-ratelimit-tokens-limit", "x-ratelimit-limit-tokens")
	s.TokensRemaining = num(h, "anthropic-ratelimit-tokens-remaining", "x-ratelimit-remaining-tokens")
	s.TokensReset = first(h, "anthropic-ratelimit-tokens-reset", "x-ratelimit-reset-tokens")
	s.InputTokensLimit = num(h, "anthropic-ratelimit-input-tokens-limit")
	s.InputTokensRemain = num(h, "anthropic-ratelimit-input-tokens-remaining")
	s.OutputTokensLimit = num(h, "anthropic-ratelimit-output-tokens-limit")
	s.OutputTokensRemain = num(h, "anthropic-ratelimit-output-tokens-remaining")
	s.RetryAfter = first(h, "retry-after")
	switch {
	case h.Get("anthropic-ratelimit-requests-limit") != "":
		s.Source = "anthropic-headers"
	case h.Get("x-ratelimit-limit-requests") != "" || h.Get("x-ratelimit-limit-tokens") != "":
		s.Source = "openai-compatible-headers"
	default:
		return s, false
	}
	return s, true
}

func (s RateSnapshot) JSON() []byte {
	b, _ := json.Marshal(s)
	return b
}
