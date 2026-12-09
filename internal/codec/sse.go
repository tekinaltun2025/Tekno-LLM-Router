package codec

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/tekinaltun/llm-router/internal/core"
)

// jsonStr, bir string'i geçerli JSON string literal'ine çevirir (Go'nun
// fmt tırnaklaması \x1b, \a gibi JSON'da geçersiz kaçışlar üretir).
func jsonStr(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// StreamStats is collected while relaying an SSE response.
type StreamStats struct {
	Usage    core.Usage
	Refusal  bool
	Text     string
	Finish   string
	Error    string
	SawUsage bool
}

// RelayStream copies or translates an SSE stream. When formats match the bytes
// are written through untouched; usage is parsed from the same bytes.
func RelayStream(dst io.Writer, src io.Reader, upstreamFormat, inboundFormat, model string, flush func()) (StreamStats, error) {
	if upstreamFormat == inboundFormat {
		return relaySame(dst, src, upstreamFormat, flush)
	}
	if upstreamFormat == core.FormatOpenAI && inboundFormat == core.FormatAnthropic {
		return relayOpenAIToAnthropic(dst, src, model, flush)
	}
	if upstreamFormat == core.FormatAnthropic && inboundFormat == core.FormatOpenAI {
		return relayAnthropicToOpenAI(dst, src, model, flush)
	}
	return StreamStats{}, fmt.Errorf("stream translation %s -> %s is not available", upstreamFormat, inboundFormat)
}

type sseEvent struct {
	Name string
	Data string
}

// readSSE yields events from an SSE stream without buffering more than a line.
func readSSE(r io.Reader, fn func(sseEvent) error) error {
	br := bufio.NewReaderSize(r, 64*1024)
	var name string
	var data []string
	for {
		line, err := br.ReadString('\n')
		if len(line) > 0 {
			trim := strings.TrimRight(line, "\r\n")
			switch {
			case trim == "":
				if len(data) > 0 {
					if e := fn(sseEvent{Name: name, Data: strings.Join(data, "\n")}); e != nil {
						return e
					}
				}
				name, data = "", nil
			case strings.HasPrefix(trim, ":"):
				// comment / heartbeat
			case strings.HasPrefix(trim, "event:"):
				name = strings.TrimSpace(strings.TrimPrefix(trim, "event:"))
			case strings.HasPrefix(trim, "data:"):
				data = append(data, strings.TrimPrefix(trim, "data:"))
			}
		}
		if err != nil {
			if len(data) > 0 {
				_ = fn(sseEvent{Name: name, Data: strings.Join(data, "\n")})
			}
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}

func relaySame(dst io.Writer, src io.Reader, format string, flush func()) (StreamStats, error) {
	var st StreamStats
	sawTerminal := false
	br := bufio.NewReaderSize(src, 64*1024)
	var pending []string
	flushPending := func() error {
		if len(pending) == 0 {
			return nil
		}
		if _, err := io.WriteString(dst, strings.Join(pending, "")); err != nil {
			return err
		}
		pending = pending[:0]
		if flush != nil {
			flush()
		}
		return nil
	}
	for {
		line, err := br.ReadString('\n')
		if len(line) > 0 {
			pending = append(pending, line)
			trim := strings.TrimRight(line, "\r\n")
			if strings.HasPrefix(trim, "data:") {
				payload := strings.TrimSpace(strings.TrimPrefix(trim, "data:"))
				if payload == "[DONE]" || strings.Contains(payload, `"message_stop"`) {
					sawTerminal = true
				}
				if payload != "" && payload != "[DONE]" {
					parseSSEUsage(format, []byte(payload), &st)
					if st.Finish != "" {
						sawTerminal = true
					}
				}
			}
			// Flush on event boundaries and periodically for large bodies.
			if trim == "" || len(pending) >= 256 {
				if e := flushPending(); e != nil {
					return st, e
				}
			}
		}
		if err != nil {
			_ = flushPending()
			if err == io.EOF {
				if !sawTerminal && st.Error == "" {
					// Temiz EOF ama bitiş olayı yok: akış kesilmiş. Gönderilen metin korunur.
					st.Error = "stream truncated"
				}
				return st, nil
			}
			return st, err
		}
	}
}

func parseSSEUsage(format string, data []byte, st *StreamStats) {
	switch format {
	case core.FormatAnthropic:
		var m struct {
			Type    string `json:"type"`
			Message *struct {
				Usage struct {
					InputTokens              int64 `json:"input_tokens"`
					OutputTokens             int64 `json:"output_tokens"`
					CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
					CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
				} `json:"usage"`
			} `json:"message"`
			Usage *struct {
				InputTokens              int64 `json:"input_tokens"`
				OutputTokens             int64 `json:"output_tokens"`
				CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
				CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
			} `json:"usage"`
			Delta *struct {
				StopReason string `json:"stop_reason"`
				Type       string `json:"type"`
				Text       string `json:"text"`
				Thinking   string `json:"thinking"`
			} `json:"delta"`
			ContentBlock *struct {
				Type string `json:"type"`
			} `json:"content_block"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(data, &m) != nil {
			return
		}
		if m.Error != nil {
			st.Error = m.Error.Message
		}
		if m.Message != nil {
			st.Usage.InputTokens = m.Message.Usage.InputTokens
			st.Usage.OutputTokens = m.Message.Usage.OutputTokens
			st.Usage.CacheWriteTokens = m.Message.Usage.CacheCreationInputTokens
			st.Usage.CacheReadTokens = m.Message.Usage.CacheReadInputTokens
			st.SawUsage = true
		}
		if m.Usage != nil {
			// message_delta carries cumulative output tokens.
			if m.Usage.OutputTokens > 0 {
				st.Usage.OutputTokens = m.Usage.OutputTokens
			}
			if m.Usage.InputTokens > 0 {
				st.Usage.InputTokens = m.Usage.InputTokens
			}
			if m.Usage.CacheCreationInputTokens > 0 {
				st.Usage.CacheWriteTokens = m.Usage.CacheCreationInputTokens
			}
			if m.Usage.CacheReadInputTokens > 0 {
				st.Usage.CacheReadTokens = m.Usage.CacheReadInputTokens
			}
			st.SawUsage = true
		}
		if m.Delta != nil {
			if m.Delta.Text != "" {
				st.Text += m.Delta.Text
			}
			if m.Delta.Thinking != "" {
				st.Text += m.Delta.Thinking
			}
			if m.Delta.StopReason != "" {
				st.Finish = m.Delta.StopReason
				if m.Delta.StopReason == "refusal" {
					st.Refusal = true
				}
			}
		}
	case core.FormatOpenAI, core.FormatResponses, core.FormatGemini:
		var m struct {
			Choices []struct {
				Delta struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					ToolCalls        []struct {
						Function struct {
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
				FinishReason string `json:"finish_reason"`
			} `json:"choices"`
			Usage *struct {
				PromptTokens        int64 `json:"prompt_tokens"`
				CompletionTokens    int64 `json:"completion_tokens"`
				PromptTokensDetails struct {
					CachedTokens int64 `json:"cached_tokens"`
				} `json:"prompt_tokens_details"`
			} `json:"usage"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(data, &m) != nil {
			return
		}
		if m.Error != nil {
			st.Error = m.Error.Message
		}
		if m.Usage != nil {
			cached := m.Usage.PromptTokensDetails.CachedTokens
			st.Usage.CacheReadTokens = cached
			st.Usage.InputTokens = m.Usage.PromptTokens - cached
			if st.Usage.InputTokens < 0 {
				st.Usage.InputTokens = 0
			}
			st.Usage.OutputTokens = m.Usage.CompletionTokens
			st.SawUsage = true
		}
		for _, c := range m.Choices {
			st.Text += c.Delta.Content
			st.Text += c.Delta.ReasoningContent
			for _, tc := range c.Delta.ToolCalls {
				st.Text += tc.Function.Arguments
			}
			if c.FinishReason != "" {
				st.Finish = c.FinishReason
				if c.FinishReason == "content_filter" {
					st.Refusal = true
				}
			}
		}
	}
}

// writeSSE olayı TEK Write çağrısında yazar (araya başka yazım girmesin).
func writeSSE(dst io.Writer, name, data string) error {
	var sb strings.Builder
	if name != "" {
		sb.WriteString("event: ")
		sb.WriteString(name)
		sb.WriteString("\n")
	}
	sb.WriteString("data: ")
	sb.WriteString(data)
	sb.WriteString("\n\n")
	_, err := io.WriteString(dst, sb.String())
	return err
}

// relayOpenAIToAnthropic translates an OpenAI-compatible stream into Anthropic
// Messages SSE, preserving tool calls and reasoning/thinking deltas.
func relayOpenAIToAnthropic(dst io.Writer, src io.Reader, model string, flush func()) (StreamStats, error) {
	var st StreamStats
	started := false
	textOpen := false
	thinkingOpen := false
	textIndex := -1
	thinkingIndex := -1
	nextIndex := 0
	toolBlocks := map[int]int{} // etkin araç anahtarı -> Anthropic blok indeksi
	toolOpen := map[int]bool{}
	toolAlias := map[int]int{}  // sağlayıcının tool_calls indeksi -> etkin anahtar
	toolIDs := map[int]string{} // etkin anahtar -> çağrı kimliği
	nextToolKey := 0
	sawDone := false
	msgID := "msg_router"
	currentModel := model
	stopReason := "end_turn"

	emit := func(name, data string) {
		_ = writeSSE(dst, name, data)
		if flush != nil {
			flush()
		}
	}
	closeText := func() {
		if textOpen {
			emit("content_block_stop", fmt.Sprintf(`{"type":"content_block_stop","index":%d}`, textIndex))
			textOpen = false
		}
	}
	closeThinking := func() {
		if thinkingOpen {
			emit("content_block_stop", fmt.Sprintf(`{"type":"content_block_stop","index":%d}`, thinkingIndex))
			thinkingOpen = false
		}
	}
	closeTools := func() {
		for idx, open := range toolOpen {
			if open {
				emit("content_block_stop", fmt.Sprintf(`{"type":"content_block_stop","index":%d}`, toolBlocks[idx]))
				toolOpen[idx] = false
			}
		}
	}
	startMsg := func() {
		if started {
			return
		}
		started = true
		emit("message_start", fmt.Sprintf(`{"type":"message_start","message":{"id":%s,"type":"message","role":"assistant","model":%s,"content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":0,"output_tokens":0}}}`, jsonStr(msgID), jsonStr(currentModel)))
	}

	err := readSSE(src, func(e sseEvent) error {
		if e.Data == "[DONE]" {
			sawDone = true
			return nil
		}
		var chunk struct {
			ID      string `json:"id"`
			Model   string `json:"model"`
			Choices []struct {
				Delta struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					ToolCalls        []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
				FinishReason *string `json:"finish_reason"`
			} `json:"choices"`
			Usage *struct {
				PromptTokens        int64 `json:"prompt_tokens"`
				CompletionTokens    int64 `json:"completion_tokens"`
				PromptTokensDetails struct {
					CachedTokens int64 `json:"cached_tokens"`
				} `json:"prompt_tokens_details"`
			} `json:"usage"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(e.Data), &chunk); err != nil {
			return nil
		}
		if chunk.Error != nil {
			st.Error = chunk.Error.Message
			emit("error", fmt.Sprintf(`{"type":"error","error":{"type":"api_error","message":%s}}`, jsonStr(chunk.Error.Message)))
			return nil
		}
		if chunk.ID != "" {
			msgID = "msg_" + chunk.ID
		}
		if chunk.Model != "" {
			currentModel = chunk.Model
		}
		startMsg()
		if chunk.Usage != nil {
			cached := chunk.Usage.PromptTokensDetails.CachedTokens
			st.Usage.CacheReadTokens = cached
			st.Usage.InputTokens = chunk.Usage.PromptTokens - cached
			if st.Usage.InputTokens < 0 {
				st.Usage.InputTokens = 0
			}
			st.Usage.OutputTokens = chunk.Usage.CompletionTokens
			st.SawUsage = true
		}
		for _, c := range chunk.Choices {
			d := c.Delta
			if d.ReasoningContent != "" {
				closeText()
				if !thinkingOpen {
					thinkingIndex = nextIndex
					nextIndex++
					emit("content_block_start", fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":{"type":"thinking","thinking":""}}`, thinkingIndex))
					thinkingOpen = true
				}
				emit("content_block_delta", fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"thinking_delta","thinking":%s}}`, thinkingIndex, jsonStr(d.ReasoningContent)))
				st.Text += d.ReasoningContent
			}
			if d.Content != "" {
				closeThinking()
				if !textOpen {
					textIndex = nextIndex
					nextIndex++
					emit("content_block_start", fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":{"type":"text","text":""}}`, textIndex))
					textOpen = true
				}
				emit("content_block_delta", fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"text_delta","text":%s}}`, textIndex, jsonStr(d.Content)))
				st.Text += d.Content
			}
			for _, tc := range d.ToolCalls {
				closeThinking()
				closeText()
				// İndeks yok/hepsi 0 ise kimlik değişince yeni blok açılır.
				idx, seen := toolAlias[tc.Index]
				if seen && tc.ID != "" && toolIDs[idx] != "" && toolIDs[idx] != tc.ID {
					seen = false
				}
				if !seen {
					idx = nextToolKey
					nextToolKey++
					toolAlias[tc.Index] = idx
					toolIDs[idx] = tc.ID
					toolBlocks[idx] = nextIndex
					nextIndex++
					name := tc.Function.Name
					emit("content_block_start", fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":{"type":"tool_use","id":%s,"name":%s,"input":{}}}`, toolBlocks[idx], jsonStr(tc.ID), jsonStr(name)))
					toolOpen[idx] = true
				}
				if tc.Function.Arguments != "" {
					emit("content_block_delta", fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"input_json_delta","partial_json":%s}}`, toolBlocks[idx], jsonStr(tc.Function.Arguments)))
					st.Text += tc.Function.Arguments
				}
			}
			if c.FinishReason != nil && *c.FinishReason != "" {
				st.Finish = *c.FinishReason
				switch *c.FinishReason {
				case "length":
					stopReason = "max_tokens"
				case "tool_calls", "function_call":
					stopReason = "tool_use"
				case "content_filter":
					stopReason = "refusal"
					st.Refusal = true
				}
			}
		}
		return nil
	})
	if err != nil {
		return st, err
	}
	closeThinking()
	closeText()
	closeTools()
	if !started {
		startMsg()
	}
	if stopReason == "end_turn" && len(toolBlocks) > 0 {
		stopReason = "tool_use" // araç çağrısı varken finish_reason "stop" olsa da
	}
	if !sawDone && st.Finish == "" && st.Error == "" {
		st.Error = "stream truncated"
	}
	usage := map[string]any{
		"input_tokens": st.Usage.InputTokens, "output_tokens": st.Usage.OutputTokens,
		"cache_read_input_tokens": st.Usage.CacheReadTokens, "cache_creation_input_tokens": st.Usage.CacheWriteTokens,
	}
	ub, _ := json.Marshal(usage)
	emit("message_delta", fmt.Sprintf(`{"type":"message_delta","delta":{"stop_reason":%s,"stop_sequence":null},"usage":%s}`, jsonStr(stopReason), ub))
	emit("message_stop", `{"type":"message_stop"}`)
	return st, nil
}

// relayAnthropicToOpenAI translates Anthropic Messages SSE into OpenAI chunks.
func relayAnthropicToOpenAI(dst io.Writer, src io.Reader, model string, flush func()) (StreamStats, error) {
	var st StreamStats
	created := time.Now().Unix()
	id := "chatcmpl-router"
	currentModel := model
	finish := ""
	sentRole := false
	openBlock := -1
	toolIndex := map[int]int{}
	nextTool := 0
	sawStop := false

	emit := func(data string) {
		_ = writeSSE(dst, "", data)
		if flush != nil {
			flush()
		}
	}
	roleChunk := func() {
		if sentRole {
			return
		}
		sentRole = true
		emit(fmt.Sprintf(`{"id":%s,"object":"chat.completion.chunk","created":%d,"model":%s,"choices":[{"index":0,"delta":{"role":"assistant"},"finish_reason":null}]}`, jsonStr(id), created, jsonStr(currentModel)))
	}
	delta := func(payload string) {
		emit(fmt.Sprintf(`{"id":%s,"object":"chat.completion.chunk","created":%d,"model":%s,"choices":[{"index":0,"delta":%s,"finish_reason":null}]}`, jsonStr(id), created, jsonStr(currentModel), payload))
	}

	err := readSSE(src, func(e sseEvent) error {
		if e.Data == "[DONE]" {
			return nil
		}
		var ev struct {
			Type    string `json:"type"`
			Message *struct {
				ID    string `json:"id"`
				Model string `json:"model"`
				Usage struct {
					InputTokens              int64 `json:"input_tokens"`
					OutputTokens             int64 `json:"output_tokens"`
					CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
					CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
				} `json:"usage"`
			} `json:"message"`
			Index        int             `json:"index"`
			ContentBlock json.RawMessage `json:"content_block"`
			Delta        struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				Thinking    string `json:"thinking"`
				PartialJSON string `json:"partial_json"`
				StopReason  string `json:"stop_reason"`
			} `json:"delta"`
			Usage *struct {
				InputTokens              int64 `json:"input_tokens"`
				OutputTokens             int64 `json:"output_tokens"`
				CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
				CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
			} `json:"usage"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(e.Data), &ev); err != nil {
			return nil
		}
		if ev.Error != nil {
			st.Error = ev.Error.Message
			emit(fmt.Sprintf(`{"error":{"message":%s,"type":"api_error"}}`, jsonStr(ev.Error.Message)))
			return nil
		}
		if ev.Message != nil {
			if ev.Message.ID != "" {
				id = "chatcmpl-" + ev.Message.ID
			}
			if ev.Message.Model != "" {
				currentModel = ev.Message.Model
			}
			st.Usage.InputTokens = ev.Message.Usage.InputTokens
			st.Usage.OutputTokens = ev.Message.Usage.OutputTokens
			st.Usage.CacheWriteTokens = ev.Message.Usage.CacheCreationInputTokens
			st.Usage.CacheReadTokens = ev.Message.Usage.CacheReadInputTokens
			st.SawUsage = true
			roleChunk()
		}
		switch ev.Type {
		case "content_block_start":
			var cb struct {
				Type string `json:"type"`
				ID   string `json:"id"`
				Name string `json:"name"`
			}
			_ = json.Unmarshal(ev.ContentBlock, &cb)
			openBlock = ev.Index
			if cb.Type == "tool_use" {
				ti := nextTool
				toolIndex[ev.Index] = ti
				nextTool++
				roleChunk()
				delta(fmt.Sprintf(`{"tool_calls":[{"index":%d,"id":%s,"type":"function","function":{"name":%s,"arguments":""}}]}`, ti, jsonStr(cb.ID), jsonStr(cb.Name)))
			}
		case "content_block_delta":
			switch ev.Delta.Type {
			case "text_delta":
				if ev.Delta.Text != "" {
					roleChunk()
					delta(fmt.Sprintf(`{"content":%s}`, jsonStr(ev.Delta.Text)))
					st.Text += ev.Delta.Text
				}
			case "thinking_delta":
				if ev.Delta.Thinking != "" {
					roleChunk()
					delta(fmt.Sprintf(`{"reasoning_content":%s}`, jsonStr(ev.Delta.Thinking)))
					st.Text += ev.Delta.Thinking
				}
			case "input_json_delta":
				if ev.Delta.PartialJSON != "" {
					ti := toolIndex[ev.Index]
					roleChunk()
					delta(fmt.Sprintf(`{"tool_calls":[{"index":%d,"function":{"arguments":%s}}]}`, ti, jsonStr(ev.Delta.PartialJSON)))
					st.Text += ev.Delta.PartialJSON
				}
			}
		case "message_delta":
			if ev.Delta.StopReason != "" {
				st.Finish = ev.Delta.StopReason
				switch ev.Delta.StopReason {
				case "max_tokens":
					finish = "length"
				case "tool_use":
					finish = "tool_calls"
				case "refusal":
					finish = "content_filter"
					st.Refusal = true
				default:
					finish = "stop"
				}
			}
			if ev.Usage != nil {
				if ev.Usage.OutputTokens > 0 {
					st.Usage.OutputTokens = ev.Usage.OutputTokens
				}
				if ev.Usage.InputTokens > 0 {
					st.Usage.InputTokens = ev.Usage.InputTokens
				}
				if ev.Usage.CacheReadInputTokens > 0 {
					st.Usage.CacheReadTokens = ev.Usage.CacheReadInputTokens
				}
				if ev.Usage.CacheCreationInputTokens > 0 {
					st.Usage.CacheWriteTokens = ev.Usage.CacheCreationInputTokens
				}
			}
		case "message_stop":
			sawStop = true
			roleChunk()
			emit(fmt.Sprintf(`{"id":%s,"object":"chat.completion.chunk","created":%d,"model":%s,"choices":[{"index":0,"delta":{},"finish_reason":%s}]}`, jsonStr(id), created, jsonStr(currentModel), jsonStr(firstNonEmpty(finish, "stop"))))
			u := map[string]any{
				"prompt_tokens":         st.Usage.InputTokens + st.Usage.CacheReadTokens + st.Usage.CacheWriteTokens,
				"completion_tokens":     st.Usage.OutputTokens,
				"total_tokens":          st.Usage.InputTokens + st.Usage.CacheReadTokens + st.Usage.CacheWriteTokens + st.Usage.OutputTokens,
				"prompt_tokens_details": map[string]any{"cached_tokens": st.Usage.CacheReadTokens},
			}
			ub, _ := json.Marshal(u)
			emit(fmt.Sprintf(`{"id":%s,"object":"chat.completion.chunk","created":%d,"model":%s,"choices":[],"usage":%s}`, jsonStr(id), created, jsonStr(currentModel), ub))
			emit("[DONE]")
		}
		_ = openBlock
		return nil
	})
	if err != nil {
		return st, err
	}
	if !sentRole {
		roleChunk()
	}
	if !sawStop && st.Error == "" {
		st.Error = "stream truncated"
	}
	return st, nil
}
