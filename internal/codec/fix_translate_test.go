package codec

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/tekinaltun/llm-router/internal/core"
)

func translateJSON(t *testing.T, inFmt, upFmt, raw string) (map[string]any, []string) {
	t.Helper()
	r, err := Parse(inFmt, []byte(raw), nil)
	if err != nil {
		t.Fatal(err)
	}
	out, warns, err := ToUpstream(r, upFmt, "upstream-model")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatal(err)
	}
	return m, warns
}

func anthropicToolUseInputs(t *testing.T, m map[string]any) []any {
	t.Helper()
	var inputs []any
	for _, msg := range m["messages"].([]any) {
		blocks, _ := msg.(map[string]any)["content"].([]any)
		for _, b := range blocks {
			if blk := b.(map[string]any); blk["type"] == "tool_use" {
				inputs = append(inputs, blk["input"])
			}
		}
	}
	return inputs
}

func openAIToolCallRequest(args string) string {
	return `{"model":"x","messages":[{"role":"user","content":"hava?"},
	{"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"get_weather","arguments":` + args + `}}]},
	{"role":"tool","tool_call_id":"call_1","content":"sunny"}]}`
}

func TestToolCallArgumentsBecomeObject(t *testing.T) {
	cases := map[string]struct {
		args string
		want map[string]any
	}{
		"json string":    {`"{\"city\":\"Paris\"}"`, map[string]any{"city": "Paris"}},
		"empty string":   {`""`, map[string]any{}},
		"null":           {`null`, map[string]any{}},
		"invalid text":   {`"not json"`, map[string]any{"_raw": "not json"}},
		"non-object":     {`"[1,2]"`, map[string]any{"_raw": "[1,2]"}},
		"already object": {`{"city":"Paris"}`, map[string]any{"city": "Paris"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			m, _ := translateJSON(t, core.FormatOpenAI, core.FormatAnthropic, openAIToolCallRequest(tc.args))
			inputs := anthropicToolUseInputs(t, m)
			if len(inputs) != 1 {
				t.Fatalf("tool_use count = %d, want 1", len(inputs))
			}
			got, ok := inputs[0].(map[string]any)
			if !ok {
				t.Fatalf("tool_use.input is %T, want object", inputs[0])
			}
			gb, _ := json.Marshal(got)
			wb, _ := json.Marshal(tc.want)
			if string(gb) != string(wb) {
				t.Errorf("tool_use.input = %s, want %s", gb, wb)
			}
		})
	}
}

func TestAnthropicImageOnlyUserMessageKept(t *testing.T) {
	raw := `{"model":"x","max_tokens":10,"messages":[{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AAAA"}}]}]}`
	m, _ := translateJSON(t, core.FormatAnthropic, core.FormatOpenAI, raw)
	msgs, _ := m["messages"].([]any)
	if len(msgs) != 1 {
		t.Fatalf("message count = %d, want 1", len(msgs))
	}
	b, _ := json.Marshal(msgs[0])
	if !strings.Contains(string(b), "data:image/png;base64,AAAA") {
		t.Errorf("image missing in upstream message: %s", b)
	}
}

func TestAnthropicSingleTextStaysString(t *testing.T) {
	raw := `{"model":"x","max_tokens":10,"messages":[{"role":"user","content":[{"type":"text","text":"merhaba"}]}]}`
	m, _ := translateJSON(t, core.FormatAnthropic, core.FormatOpenAI, raw)
	msgs := m["messages"].([]any)
	if c := msgs[0].(map[string]any)["content"]; c != "merhaba" {
		t.Errorf("content = %v, want plain string", c)
	}
}

func TestAnthropicToolResultImageMovedToUserMessage(t *testing.T) {
	raw := `{"model":"x","max_tokens":10,"messages":[
	{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"screenshot","input":{}},{"type":"tool_use","id":"t2","name":"read","input":{}}]},
	{"role":"user","content":[
	  {"type":"tool_result","tool_use_id":"t1","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AAAA"}}]},
	  {"type":"tool_result","tool_use_id":"t2","content":[{"type":"text","text":"ok"}]}]}]}`
	m, warns := translateJSON(t, core.FormatAnthropic, core.FormatOpenAI, raw)
	msgs := m["messages"].([]any)
	roles := make([]string, len(msgs))
	for i, x := range msgs {
		roles[i], _ = x.(map[string]any)["role"].(string)
	}
	if strings.Join(roles, ",") != "assistant,tool,tool,user" {
		t.Fatalf("roles = %v, want assistant,tool,tool,user", roles)
	}
	if c, _ := msgs[1].(map[string]any)["content"].(string); c == "" {
		t.Error("tool message content must not be empty")
	}
	if c := msgs[2].(map[string]any)["content"]; c != "ok" {
		t.Errorf("second tool message content = %v, want ok", c)
	}
	b, _ := json.Marshal(msgs[3])
	if !strings.Contains(string(b), "data:image/png;base64,AAAA") {
		t.Errorf("tool image missing in trailing user message: %s", b)
	}
	if !strings.Contains(strings.Join(warns, " "), "tool_result images") {
		t.Errorf("warning missing: %v", warns)
	}
}

func TestAnthropicToolResultTextKeptWithImage(t *testing.T) {
	raw := `{"model":"x","max_tokens":10,"messages":[
	{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"read","input":{}}]},
	{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":[{"type":"text","text":"caption"},{"type":"image","source":{"type":"url","url":"https://example.com/a.png"}}]},{"type":"text","text":"devam"}]}]}`
	m, _ := translateJSON(t, core.FormatAnthropic, core.FormatOpenAI, raw)
	msgs := m["messages"].([]any)
	if len(msgs) != 3 {
		t.Fatalf("message count = %d, want 3", len(msgs))
	}
	if c := msgs[1].(map[string]any)["content"]; c != "caption" {
		t.Errorf("tool content = %v, want caption", c)
	}
	b, _ := json.Marshal(msgs[2])
	if !strings.Contains(string(b), "https://example.com/a.png") || !strings.Contains(string(b), "devam") {
		t.Errorf("user message lost text or image: %s", b)
	}
}

func TestOpenAIMultipleSystemMessagesAllKept(t *testing.T) {
	raw := `{"model":"x","messages":[{"role":"system","content":"RULE-A"},{"role":"developer","content":"RULE-B"},{"role":"user","content":"hi"},{"role":"developer","content":"RULE-C"}]}`
	m, _ := translateJSON(t, core.FormatOpenAI, core.FormatAnthropic, raw)
	if got := m["system"]; got != "RULE-A\n\nRULE-B\n\nRULE-C" {
		t.Errorf("system = %q", got)
	}
	for _, x := range m["messages"].([]any) {
		if role := x.(map[string]any)["role"]; role != "user" && role != "assistant" {
			t.Errorf("unexpected role %v in anthropic messages", role)
		}
	}
}

func TestAnthropicSystemBlocksSeparated(t *testing.T) {
	raw := `{"model":"x","max_tokens":10,"system":[{"type":"text","text":"First rule."},{"type":"text","text":"Second rule."}],"messages":[{"role":"user","content":"hi"}]}`
	m, _ := translateJSON(t, core.FormatAnthropic, core.FormatOpenAI, raw)
	sys := m["messages"].([]any)[0].(map[string]any)["content"]
	if sys != "First rule.\n\nSecond rule." {
		t.Errorf("system = %q", sys)
	}
}

func TestOpenAIUnmappedParamsWarn(t *testing.T) {
	raw := `{"model":"x","response_format":{"type":"json_object"},"parallel_tool_calls":false,"messages":[{"role":"user","content":"json ver"}]}`
	m, warns := translateJSON(t, core.FormatOpenAI, core.FormatAnthropic, raw)
	for _, k := range []string{"response_format", "parallel_tool_calls"} {
		if _, carried := m[k]; carried {
			t.Errorf("%s must not be sent to Anthropic", k)
		}
		found := false
		for _, w := range warns {
			if strings.Contains(w, "parameter "+k+" has no equivalent") {
				found = true
			}
		}
		if !found {
			t.Errorf("no warning for %s: %v", k, warns)
		}
	}
}

// Akışta kullanılan, Go %q ile geçersiz JSON üreten metinler.
var streamNastyTexts = map[string]string{
	"ESC (ANSI)":      "\x1b[31mred\x1b[0m",
	"BEL":             "ding\a",
	"flag emoji tags": "\U0001F3F4\U000E0067\U000E0062\U000E0065\U000E006E\U000E0067\U000E007F",
	"quotes/newline":  "a\"b\\c\nd ",
	"plain":           "hello",
}

func sseDataLines(t *testing.T, out string) []map[string]any {
	t.Helper()
	var events []map[string]any
	for _, line := range strings.Split(out, "\n") {
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		payload := strings.TrimPrefix(line, "data: ")
		if payload == "[DONE]" {
			continue
		}
		if !json.Valid([]byte(payload)) {
			t.Errorf("invalid JSON event: %s", line)
			continue
		}
		var m map[string]any
		_ = json.Unmarshal([]byte(payload), &m)
		events = append(events, m)
	}
	return events
}

func TestStreamOpenAIToAnthropicValidJSON(t *testing.T) {
	for name, text := range streamNastyTexts {
		t.Run(name, func(t *testing.T) {
			enc := func(v any) string { b, _ := json.Marshal(v); return string(b) }
			chunks := []string{
				`{"id":` + enc("c-"+text) + `,"model":` + enc("m-"+text) + `,"choices":[{"index":0,"delta":{"reasoning_content":` + enc(text) + `},"finish_reason":null}]}`,
				`{"id":"c1","model":"m","choices":[{"index":0,"delta":{"content":` + enc(text) + `},"finish_reason":null}]}`,
				`{"id":"c1","model":"m","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":` + enc("id"+text) + `,"function":{"name":` + enc("fn"+text) + `,"arguments":` + enc(text) + `}}]},"finish_reason":null}]}`,
				`{"id":"c1","model":"m","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
			}
			var sse strings.Builder
			for _, c := range chunks {
				sse.WriteString("data: " + c + "\n\n")
			}
			sse.WriteString("data: [DONE]\n\n")
			var buf bytes.Buffer
			if _, err := relayOpenAIToAnthropic(&buf, strings.NewReader(sse.String()), "m", nil); err != nil {
				t.Fatal(err)
			}
			var thinking, got, partial, toolName, toolID string
			for _, ev := range sseDataLines(t, buf.String()) {
				d, _ := ev["delta"].(map[string]any)
				switch d["type"] {
				case "thinking_delta":
					thinking += d["thinking"].(string)
				case "text_delta":
					got += d["text"].(string)
				case "input_json_delta":
					partial += d["partial_json"].(string)
				}
				if cb, _ := ev["content_block"].(map[string]any); cb["type"] == "tool_use" {
					toolName, toolID = cb["name"].(string), cb["id"].(string)
				}
			}
			if thinking != text || got != text || partial != text || toolName != "fn"+text || toolID != "id"+text {
				t.Errorf("round trip mismatch: thinking=%q text=%q partial=%q name=%q id=%q", thinking, got, partial, toolName, toolID)
			}
		})
	}
}

func TestStreamAnthropicToOpenAIValidJSON(t *testing.T) {
	for name, text := range streamNastyTexts {
		t.Run(name, func(t *testing.T) {
			enc := func(v any) string { b, _ := json.Marshal(v); return string(b) }
			events := []string{
				`{"type":"message_start","message":{"id":` + enc("msg"+text) + `,"model":` + enc("m-"+text) + `,"usage":{"input_tokens":1,"output_tokens":0}}}`,
				`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
				`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":` + enc(text) + `}}`,
				`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":` + enc(text) + `}}`,
				`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":` + enc("id"+text) + `,"name":` + enc("fn"+text) + `,"input":{}}}`,
				`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":` + enc(text) + `}}`,
				`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}`,
				`{"type":"message_stop"}`,
			}
			var sse strings.Builder
			for _, e := range events {
				var h struct {
					Type string `json:"type"`
				}
				_ = json.Unmarshal([]byte(e), &h)
				sse.WriteString("event: " + h.Type + "\ndata: " + e + "\n\n")
			}
			var buf bytes.Buffer
			if _, err := relayAnthropicToOpenAI(&buf, strings.NewReader(sse.String()), "m", nil); err != nil {
				t.Fatal(err)
			}
			var got, thinking, partial, toolName, toolID string
			for _, ev := range sseDataLines(t, buf.String()) {
				choices, _ := ev["choices"].([]any)
				if len(choices) == 0 {
					continue
				}
				d, _ := choices[0].(map[string]any)["delta"].(map[string]any)
				if s, ok := d["content"].(string); ok {
					got += s
				}
				if s, ok := d["reasoning_content"].(string); ok {
					thinking += s
				}
				if tcs, ok := d["tool_calls"].([]any); ok {
					fn := tcs[0].(map[string]any)["function"].(map[string]any)
					if n, ok := fn["name"].(string); ok {
						toolName = n
						toolID = tcs[0].(map[string]any)["id"].(string)
					}
					if a, ok := fn["arguments"].(string); ok {
						partial += a
					}
				}
			}
			if got != text || thinking != text || partial != text || toolName != "fn"+text || toolID != "id"+text {
				t.Errorf("round trip mismatch: text=%q thinking=%q partial=%q name=%q id=%q", got, thinking, partial, toolName, toolID)
			}
		})
	}
}
