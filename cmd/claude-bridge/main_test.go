package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBuildPrompt(t *testing.T) {
	sys, prompt, err := buildPrompt([]chatMessage{
		{Role: "system", Content: json.RawMessage(`"Kısa yanıt ver."`)},
		{Role: "user", Content: json.RawMessage(`"Merhaba"`)},
		{Role: "assistant", Content: json.RawMessage(`"Selam"`)},
		{Role: "user", Content: json.RawMessage(`[{"type":"text","text":"Nasılsın?"}]`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if sys != "Kısa yanıt ver." {
		t.Fatalf("system = %q", sys)
	}
	if !strings.Contains(prompt, "User: Merhaba") || !strings.Contains(prompt, "Assistant: Selam") || !strings.Contains(prompt, "User: Nasılsın?") {
		t.Fatalf("prompt = %q", prompt)
	}
}

func TestBuildPromptRequiresUser(t *testing.T) {
	if _, _, err := buildPrompt([]chatMessage{{Role: "system", Content: json.RawMessage(`"x"`)}}); err == nil {
		t.Fatal("kullanıcı mesajı yokken hata bekleniyordu")
	}
}

func TestResolveModel(t *testing.T) {
	for _, in := range []string{"sonnet", "SONNET", "claudecode/sonnet", "provider/Opus"} {
		if _, ok := resolveModel(in); !ok {
			t.Fatalf("%q çözümlenemedi", in)
		}
	}
	if _, ok := resolveModel("gpt-4"); ok {
		t.Fatal("desteklenmeyen model kabul edildi")
	}
}

func TestClaudeArgsDisableTools(t *testing.T) {
	b := &bridge{}
	args := strings.Join(b.claudeArgs("sonnet", "sys", false), " ")
	for _, want := range []string{"--tools ", "--no-session-persistence", "--output-format json", "--model sonnet", "--strict-mcp-config", "--disable-slash-commands"} {
		if !strings.Contains(args, want) {
			t.Fatalf("argümanlarda %q yok: %s", want, args)
		}
	}
	streamArgs := strings.Join(b.claudeArgs("haiku", "sys", true), " ")
	if !strings.Contains(streamArgs, "stream-json") || !strings.Contains(streamArgs, "--include-partial-messages") {
		t.Fatalf("akış argümanları eksik: %s", streamArgs)
	}
}

func TestOpenAIUsageSumsCache(t *testing.T) {
	u := openAIUsage(claudeUsage{InputTokens: 2, OutputTokens: 4, CacheCreationTokens: 10, CacheReadTokens: 5})
	if u["prompt_tokens"] != 17 || u["completion_tokens"] != 4 || u["total_tokens"] != 21 {
		t.Fatalf("usage = %#v", u)
	}
}

func TestResolveModelPattern(t *testing.T) {
	for _, in := range []string{"claude-opus-5-5", "claude-sonnet-4-6[1m]", "x/claude-haiku-9.1"} {
		if _, ok := resolveModel(in); !ok {
			t.Fatalf("%q reddedildi", in)
		}
	}
	for _, in := range []string{"claude-", "claude--x", "claude-a b", "claude-a;rm", "claude-" + strings.Repeat("a", 60), "claude-x[1m", "-p"} {
		if _, ok := resolveModel(in); ok {
			t.Fatalf("%q kabul edildi", in)
		}
	}
}

func TestLocalOnly(t *testing.T) {
	h := localOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	do := func(path, host, origin string) int {
		r := httptest.NewRequest("GET", path, nil)
		r.Host = host
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for _, host := range []string{"127.0.0.1:8791", "localhost", "[::1]:8791", "LOCALHOST:1"} {
		if c := do("/v1/models", host, ""); c != 200 {
			t.Fatalf("%s -> %d", host, c)
		}
	}
	if c := do("/v1/models", "evil.com", ""); c != 403 {
		t.Fatalf("evil host -> %d", c)
	}
	if c := do("/v1/models", "127.0.0.1:8791", "http://evil.com"); c != 403 {
		t.Fatalf("origin -> %d", c)
	}
	if c := do("/health", "evil.com", "http://evil.com"); c != 200 {
		t.Fatalf("health -> %d", c)
	}
}
