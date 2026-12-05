package main

import (
	"encoding/json"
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
	args := strings.Join(b.claudeArgs("sonnet", "sys", "merhaba", false), " ")
	for _, want := range []string{"--tools ", "--no-session-persistence", "--output-format json", "--model sonnet"} {
		if !strings.Contains(args, want) {
			t.Fatalf("argümanlarda %q yok: %s", want, args)
		}
	}
	streamArgs := strings.Join(b.claudeArgs("haiku", "sys", "merhaba", true), " ")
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
