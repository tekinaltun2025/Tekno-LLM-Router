package codec

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/tekinaltun/llm-router/internal/core"
)

func TestResponsesToolRoundTripToOpenAI(t *testing.T) {
	raw := `{"model":"m","tool_choice":"none","input":[
	 {"role":"user","content":"hava?"},
	 {"type":"function_call","call_id":"c1","name":"weather","arguments":"{\"city\":\"X\"}"},
	 {"type":"function_call_output","call_id":"c1","output":"sunny"}]}`
	m, _ := translateJSON(t, core.FormatResponses, core.FormatOpenAI, raw)
	if m["tool_choice"] != "none" {
		t.Fatalf("tool_choice = %v", m["tool_choice"])
	}
	msgs := m["messages"].([]any)
	if len(msgs) != 3 {
		t.Fatalf("mesaj sayısı %d: %v", len(msgs), msgs)
	}
	a := msgs[1].(map[string]any)
	calls := a["tool_calls"].([]any)
	if a["role"] != "assistant" || len(calls) != 1 || calls[0].(map[string]any)["id"] != "c1" {
		t.Fatalf("assistant çağrısı: %v", a)
	}
	tm := msgs[2].(map[string]any)
	if tm["role"] != "tool" || tm["tool_call_id"] != "c1" || tm["content"] != "sunny" {
		t.Fatalf("tool mesajı: %v", tm)
	}
}

func TestResponsesFunctionToolChoiceNested(t *testing.T) {
	raw := `{"model":"m","input":"x","tool_choice":{"type":"function","name":"w"}}`
	m, _ := translateJSON(t, core.FormatResponses, core.FormatOpenAI, raw)
	tc := m["tool_choice"].(map[string]any)
	if tc["function"].(map[string]any)["name"] != "w" {
		t.Fatalf("tool_choice = %v", tc)
	}
}

func TestGeminiToolIDsUniqueAndMatched(t *testing.T) {
	raw := `{"contents":[
	 {"role":"user","parts":[{"text":"go"}]},
	 {"role":"model","parts":[{"functionCall":{"name":"f","args":{"a":1}}},{"functionCall":{"name":"f","args":{"a":2}}}]},
	 {"role":"user","parts":[{"functionResponse":{"name":"f","response":{"r":1}}},{"functionResponse":{"name":"f","response":{"r":2}}}]}]}`
	m, _ := translateJSON(t, core.FormatGemini, core.FormatOpenAI, raw)
	msgs := m["messages"].([]any)
	var callIDs, resIDs []string
	for _, x := range msgs {
		mm := x.(map[string]any)
		for _, c := range asSlice(mm["tool_calls"]) {
			callIDs = append(callIDs, c.(map[string]any)["id"].(string))
		}
		if mm["role"] == "tool" {
			resIDs = append(resIDs, mm["tool_call_id"].(string))
		}
	}
	if len(callIDs) != 2 || callIDs[0] == callIDs[1] {
		t.Fatalf("çağrı kimlikleri çakışıyor: %v", callIDs)
	}
	if len(resIDs) != 2 || resIDs[0] != callIDs[0] || resIDs[1] != callIDs[1] {
		t.Fatalf("yanıtlar eşleşmiyor: %v vs %v", resIDs, callIDs)
	}
}

func asSlice(v any) []any {
	s, _ := v.([]any)
	return s
}

func TestOpenAIStopStringBecomesArray(t *testing.T) {
	m, _ := translateJSON(t, core.FormatOpenAI, core.FormatAnthropic, `{"model":"m","stop":"END","messages":[{"role":"user","content":"x"}]}`)
	ss, ok := m["stop_sequences"].([]any)
	if !ok || len(ss) != 1 || ss[0] != "END" {
		t.Fatalf("stop_sequences = %v", m["stop_sequences"])
	}
}

func TestOpenAIResponseToolCallsStopReason(t *testing.T) {
	body := `{"id":"1","choices":[{"message":{"content":"","tool_calls":[{"id":"t","function":{"name":"f","arguments":""}}]},"finish_reason":"stop"}],"usage":{}}`
	out, err := openAIResponseToAnthropic([]byte(body), "m")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	_ = json.Unmarshal(out, &m)
	if m["stop_reason"] != "tool_use" {
		t.Fatalf("stop_reason = %v", m["stop_reason"])
	}
	blk := m["content"].([]any)[0].(map[string]any)
	if in, _ := blk["input"].(map[string]any); len(in) != 0 {
		t.Fatalf("boş argüman {} olmalı: %v", blk["input"])
	}
}

func TestGeminiResponseInvalidArgsMarshals(t *testing.T) {
	body := `{"choices":[{"message":{"content":"","tool_calls":[{"function":{"name":"f","arguments":"{bad"}}]}}],"usage":{}}`
	if _, err := openAIResponseToGemini([]byte(body), "m"); err != nil {
		t.Fatalf("Marshal hatası: %v", err)
	}
	body2 := `{"choices":[{"message":{"content":"","tool_calls":[{"function":{"name":"f","arguments":""}}]}}],"usage":{}}`
	if _, err := openAIResponseToGemini([]byte(body2), "m"); err != nil {
		t.Fatalf("boş argümanda hata: %v", err)
	}
}

func TestSSEWriteSingleWrite(t *testing.T) {
	var w countWriter
	_ = writeSSE(&w, "ev", "{}")
	if w.n != 1 || w.buf.String() != "event: ev\ndata: {}\n\n" {
		t.Fatalf("n=%d %q", w.n, w.buf.String())
	}
}

type countWriter struct {
	n   int
	buf bytes.Buffer
}

func (c *countWriter) Write(p []byte) (int, error) { c.n++; return c.buf.Write(p) }

func TestRelaySameTruncatedStream(t *testing.T) {
	trunc := "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n"
	var out bytes.Buffer
	st, err := RelayStream(&out, strings.NewReader(trunc), core.FormatOpenAI, core.FormatOpenAI, "m", nil)
	if err != nil || st.Error != "stream truncated" || !strings.Contains(out.String(), "hi") {
		t.Fatalf("st=%+v err=%v", st, err)
	}
	ok := trunc + "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"
	st, _ = RelayStream(&bytes.Buffer{}, strings.NewReader(ok), core.FormatOpenAI, core.FormatOpenAI, "m", nil)
	if st.Error != "" {
		t.Fatalf("tam akış hata verdi: %s", st.Error)
	}
}

func TestOpenAIStreamParallelToolCallsAllIndexZero(t *testing.T) {
	src := "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"a\",\"function\":{\"name\":\"f\",\"arguments\":\"{}\"}}]}}]}\n\n" +
		"data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"b\",\"function\":{\"name\":\"g\",\"arguments\":\"{}\"}}]}}]}\n\n" +
		"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"
	var out bytes.Buffer
	st, err := RelayStream(&out, strings.NewReader(src), core.FormatOpenAI, core.FormatAnthropic, "m", nil)
	if err != nil || st.Error != "" {
		t.Fatalf("%v %+v", err, st)
	}
	s := out.String()
	if strings.Count(s, `"type":"tool_use"`) != 2 {
		t.Fatalf("iki tool_use bloğu beklenirdi:\n%s", s)
	}
	if !strings.Contains(s, `"stop_reason":"tool_use"`) {
		t.Fatalf("stop_reason tool_use olmalı:\n%s", s)
	}
}
