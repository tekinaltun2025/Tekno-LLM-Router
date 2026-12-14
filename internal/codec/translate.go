package codec

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/tekinaltun/llm-router/internal/core"
)

func topLevelKeys(raw []byte) []string {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func unsupportedWarnings(raw []byte, allowed map[string]bool, mapped map[string]string) []string {
	var out []string
	for _, k := range topLevelKeys(raw) {
		if allowed[k] {
			continue
		}
		if to, ok := mapped[k]; ok {
			out = append(out, "parameter "+k+" was mapped to "+to)
			continue
		}
		out = append(out, "parameter "+k+" has no equivalent in the target format and was not sent")
	}
	return out
}

// RewriteModel replaces only the top-level "model" value, preserving every
// other byte of the request. This is what allows same-format pass-through to
// remain byte-identical apart from the routed model name.
func RewriteModel(body []byte, model string) ([]byte, error) {
	start, end, ok := findTopLevelString(body, "model")
	if !ok {
		return nil, fmt.Errorf("request has no top-level model field")
	}
	quoted, _ := json.Marshal(model)
	out := make([]byte, 0, len(body)-(end-start)+len(quoted))
	out = append(out, body[:start]...)
	out = append(out, quoted...)
	out = append(out, body[end:]...)
	return out, nil
}

// findTopLevelString returns the byte span of the value of key at depth 1.
func findTopLevelString(b []byte, key string) (int, int, bool) {
	i := 0
	depth := 0
	for i < len(b) {
		switch b[i] {
		case '{', '[':
			depth++
			i++
		case '}', ']':
			depth--
			i++
		case '"':
			ks, ke, _, n := scanString(b, i)
			if depth == 1 {
				j := skipWS(b, n)
				if j < len(b) && b[j] == ':' {
					j = skipWS(b, j+1)
					if string(b[ks:ke]) == key && j < len(b) && b[j] == '"' {
						_, _, _, ne := scanString(b, j)
						return j, ne, true
					}
					i = skipValue(b, j)
					continue
				}
			}
			i = n
		default:
			i++
		}
	}
	return 0, 0, false
}

func skipWS(b []byte, i int) int {
	for i < len(b) && (b[i] == ' ' || b[i] == '\t' || b[i] == '\n' || b[i] == '\r') {
		i++
	}
	return i
}

// scanString scans a JSON string starting at the opening quote. It returns the
// unescaped-key span (contents) and the index after the closing quote.
func scanString(b []byte, start int) (ks, ke int, val []byte, next int) {
	i := start + 1
	for i < len(b) {
		if b[i] == '\\' {
			i += 2
			continue
		}
		if b[i] == '"' {
			return start + 1, i, b[start+1 : i], i + 1
		}
		i++
	}
	return start + 1, len(b), b[start+1:], len(b)
}

func skipValue(b []byte, i int) int {
	depth := 0
	inStr := false
	for i < len(b) {
		c := b[i]
		if inStr {
			if c == '\\' {
				i += 2
				continue
			}
			if c == '"' {
				inStr = false
			}
			i++
			continue
		}
		switch c {
		case '"':
			inStr = true
		case '{', '[':
			depth++
		case '}', ']':
			if depth == 0 {
				return i
			}
			depth--
			if depth == 0 {
				return i + 1
			}
		case ',':
			if depth == 0 {
				return i
			}
		}
		i++
	}
	return i
}

// ToUpstream converts an inbound request to the wire format a provider speaks.
// When formats match, the original body is returned with only the model name
// replaced. Unsupported parameters produce warnings, never silent drops.
func ToUpstream(r *core.ChatRequest, upstreamFormat, upstreamModel string) ([]byte, []string, error) {
	out, warns, err := toUpstream(r, upstreamFormat, upstreamModel)
	if err == nil && r.Format != upstreamFormat {
		warns = append(warns, droppedMediaWarnings(r, upstreamFormat)...)
	}
	return out, warns, err
}

// droppedMediaWarnings: biçimler arası çeviri ses, video ve belge (PDF)
// parçalarını taşımaz; bu parçalar gövdeden çıkar. Sessiz kalmak yerine
// her tür için bir uyarı üretir.
func droppedMediaWarnings(r *core.ChatRequest, upstreamFormat string) []string {
	var out []string
	for _, n := range r.Needs {
		switch n {
		case core.CapAudio, core.CapVideo, core.CapPDF:
			out = append(out, fmt.Sprintf("%s content was dropped: the %s to %s translation cannot carry it; send it in the provider's native format", n, r.Format, upstreamFormat))
		}
	}
	return out
}

func toUpstream(r *core.ChatRequest, upstreamFormat, upstreamModel string) ([]byte, []string, error) {
	if r.Format == upstreamFormat {
		out, err := RewriteModel(r.Raw, upstreamModel)
		return out, nil, err
	}
	switch upstreamFormat {
	case core.FormatOpenAI:
		switch r.Format {
		case core.FormatAnthropic:
			return anthropicToOpenAI(r, upstreamModel)
		case core.FormatResponses:
			return responsesToOpenAI(r, upstreamModel)
		case core.FormatGemini:
			return geminiToOpenAI(r, upstreamModel)
		}
	case core.FormatAnthropic:
		switch r.Format {
		case core.FormatOpenAI:
			return openAIToAnthropic(r, upstreamModel)
		case core.FormatResponses:
			if b, w, err := responsesToOpenAI(r, upstreamModel); err == nil {
				r2, err := Parse(core.FormatOpenAI, b, nil)
				if err == nil {
					b2, w2, err := openAIToAnthropic(r2, upstreamModel)
					return b2, append(w, w2...), err
				}
			}
		case core.FormatGemini:
			if b, w, err := geminiToOpenAI(r, upstreamModel); err == nil {
				r2, err := Parse(core.FormatOpenAI, b, nil)
				if err == nil {
					b2, w2, err := openAIToAnthropic(r2, upstreamModel)
					return b2, append(w, w2...), err
				}
			}
		}
	case core.FormatGemini:
		// Gemini native is only used for stage-3 inbound; route via its
		// OpenAI-compatible endpoint instead.
	}
	return nil, nil, fmt.Errorf("translation from %s to %s is not available", r.Format, upstreamFormat)
}

func anthropicToOpenAI(r *core.ChatRequest, model string) ([]byte, []string, error) {
	var warnings []string
	warnings = append(warnings, unsupportedWarnings(r.Raw, map[string]bool{
		"model": true, "system": true, "messages": true, "tools": true, "max_tokens": true,
		"temperature": true, "top_p": true, "stop_sequences": true, "stream": true, "metadata": true,
		"tool_choice": true,
	}, map[string]string{"stop_sequences": "stop", "metadata": "user", "top_p": "top_p"})...)
	out := map[string]any{
		"model":    model,
		"messages": []any{},
	}
	if r.Stream {
		out["stream"] = true
		out["stream_options"] = map[string]any{"include_usage": true}
	}
	if r.MaxTokens > 0 {
		out["max_tokens"] = r.MaxTokens
	}
	if r.Temperature != nil {
		out["temperature"] = *r.Temperature
	}
	if raw := topLevelMap(r.Raw); raw != nil {
		if v, ok := raw["top_p"]; ok {
			out["top_p"] = v
		}
		if v, ok := raw["stop_sequences"]; ok {
			out["stop"] = v
		}
		if v, ok := raw["tool_choice"]; ok {
			out["tool_choice"] = anthropicToolChoice(v)
		}
		if v, ok := raw["metadata"]; ok {
			var md map[string]any
			if json.Unmarshal(v, &md) == nil {
				if uid, ok := md["user_id"].(string); ok {
					out["user"] = uid
				}
			}
		}
	}
	var msgs []any
	if r.System != "" {
		msgs = append(msgs, map[string]any{"role": "system", "content": r.System})
	}
	toolImageWarned := false
	for _, m := range r.Messages {
		role := m.Role
		if role == "assistant" {
			msg := map[string]any{"role": "assistant"}
			var text strings.Builder
			var toolCalls []any
			var reasoning strings.Builder
			for _, c := range m.Content {
				switch c.Type {
				case "text":
					text.WriteString(c.Text)
				case "thinking", "redacted_thinking":
					reasoning.WriteString(c.Thinking)
				case "tool_use":
					toolCalls = append(toolCalls, map[string]any{
						"id": c.ToolCallID, "type": "function",
						"function": map[string]any{"name": c.ToolName, "arguments": jsonString(c.ToolInput)},
					})
				case "image":
					warnings = append(warnings, "assistant image blocks are not supported by OpenAI chat format")
				}
			}
			if reasoning.Len() > 0 {
				msg["reasoning_content"] = reasoning.String()
			}
			if text.Len() > 0 {
				msg["content"] = text.String()
			} else {
				msg["content"] = nil
			}
			if len(toolCalls) > 0 {
				msg["tool_calls"] = toolCalls
			}
			msgs = append(msgs, msg)
			continue
		}
		// Tool results and user content.
		var parts []any
		var toolImages []any
		for _, c := range m.Content {
			switch c.Type {
			case "text":
				parts = append(parts, map[string]any{"type": "text", "text": c.Text})
			case "image":
				url := c.ImageURL
				if url == "" && c.ImageB64 != "" {
					mt := c.MediaType
					if mt == "" {
						mt = "image/png"
					}
					url = "data:" + mt + ";base64," + c.ImageB64
				}
				parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]any{"url": url}})
			case "tool_result":
				content, imgs := toolResultContent(c.ToolResult)
				if len(imgs) > 0 {
					if content == "" {
						content = "[image moved to the following user message]"
					}
					toolImages = append(toolImages, imgs...)
					if !toolImageWarned {
						toolImageWarned = true
						warnings = append(warnings, "tool_result images were moved to the following user message: the OpenAI chat format only carries text in tool messages")
					}
				}
				msgs = append(msgs, map[string]any{
					"role": "tool", "tool_call_id": c.ToolCallID, "content": content,
				})
			}
		}
		// Araç mesajları bitişik kalmalı; görseller sondaki kullanıcı mesajına eklenir.
		parts = append(parts, toolImages...)
		if len(parts) > 0 {
			if len(parts) == 1 {
				if p, ok := parts[0].(map[string]any); ok && p["type"] == "text" {
					msgs = append(msgs, map[string]any{"role": roleOrUser(role), "content": p["text"]})
					continue
				}
			}
			msgs = append(msgs, map[string]any{"role": roleOrUser(role), "content": parts})
		}
	}
	if r.HasCacheMarkers {
		warnings = append(warnings, "cache_control markers were dropped: the OpenAI chat format has no equivalent; provider-side automatic caching still applies")
	}
	out["messages"] = msgs
	if len(r.Tools) > 0 {
		tools := make([]any, 0, len(r.Tools))
		for _, t := range r.Tools {
			schema := t.InputSchema
			if len(schema) == 0 {
				schema = json.RawMessage(`{"type":"object","properties":{}}`)
			}
			tools = append(tools, map[string]any{"type": "function", "function": map[string]any{
				"name": t.Name, "description": t.Description, "parameters": schema,
			}})
		}
		out["tools"] = tools
	}
	b, err := json.Marshal(out)
	return b, warnings, err
}

func topLevelMap(raw []byte) map[string]json.RawMessage {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	return m
}

func anthropicToolChoice(raw json.RawMessage) any {
	var v struct {
		Type string `json:"type"`
		Name string `json:"name"`
	}
	if json.Unmarshal(raw, &v) != nil {
		return "auto"
	}
	switch v.Type {
	case "any":
		return "required"
	case "tool":
		return map[string]any{"type": "function", "function": map[string]any{"name": v.Name}}
	case "none":
		return "none"
	}
	return "auto"
}

func openAIToolChoice(raw json.RawMessage) any {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		switch s {
		case "required":
			return map[string]any{"type": "any"}
		case "none":
			return map[string]any{"type": "none"}
		}
		return map[string]any{"type": "auto"}
	}
	var v struct {
		Type     string `json:"type"`
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	}
	if json.Unmarshal(raw, &v) == nil && v.Function.Name != "" {
		return map[string]any{"type": "tool", "name": v.Function.Name}
	}
	return map[string]any{"type": "auto"}
}

func roleOrUser(r string) string {
	if r == "" || r == "tool" {
		return "user"
	}
	return r
}

func jsonString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return "{}"
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	return string(raw)
}

// toolResultContent, tool_result içeriğinden metni ve image_url parçalarını ayırır.
func toolResultContent(raw json.RawMessage) (string, []any) {
	var parts []map[string]any
	if json.Unmarshal(raw, &parts) != nil {
		return toolResultText(raw), nil
	}
	var sb strings.Builder
	var imgs []any
	for _, p := range parts {
		if t, ok := p["text"].(string); ok {
			sb.WriteString(t)
		}
		if p["type"] != "image" {
			continue
		}
		src, _ := p["source"].(map[string]any)
		url, _ := src["url"].(string)
		if data, _ := src["data"].(string); data != "" {
			mt, _ := src["media_type"].(string)
			if mt == "" {
				mt = "image/png"
			}
			url = "data:" + mt + ";base64," + data
		}
		if url != "" {
			imgs = append(imgs, map[string]any{"type": "image_url", "image_url": map[string]any{"url": url}})
		}
	}
	return sb.String(), imgs
}

func toolResultText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	var parts []map[string]any
	if err := json.Unmarshal(raw, &parts); err == nil {
		var sb strings.Builder
		for _, p := range parts {
			if t, ok := p["text"].(string); ok {
				sb.WriteString(t)
			}
		}
		return sb.String()
	}
	return string(raw)
}

func openAIToAnthropic(r *core.ChatRequest, model string) ([]byte, []string, error) {
	var warnings []string
	warnings = append(warnings, unsupportedWarnings(r.Raw, map[string]bool{
		"model": true, "messages": true, "tools": true, "max_tokens": true, "max_completion_tokens": true,
		"temperature": true, "top_p": true, "stop": true, "stream": true, "stream_options": true,
		"tool_choice": true, "user": true,
	}, map[string]string{"stop": "stop_sequences", "max_completion_tokens": "max_tokens"})...)
	out := map[string]any{
		"model":  model,
		"stream": r.Stream,
	}
	mt := r.MaxTokens
	if mt <= 0 {
		mt = 4096
	}
	out["max_tokens"] = mt
	if r.Temperature != nil {
		out["temperature"] = *r.Temperature
	}
	if raw := topLevelMap(r.Raw); raw != nil {
		if v, ok := raw["top_p"]; ok {
			out["top_p"] = v
		}
		if v, ok := raw["stop"]; ok {
			var one string
			if json.Unmarshal(v, &one) == nil {
				out["stop_sequences"] = []string{one}
			} else {
				out["stop_sequences"] = v
			}
		}
		if v, ok := raw["tool_choice"]; ok {
			out["tool_choice"] = openAIToolChoice(v)
		}
	}
	if r.System != "" {
		out["system"] = r.System
	}
	var msgs []any
	for _, m := range r.Messages {
		switch m.Role {
		case "system", "developer":
			if r.System == "" {
				out["system"] = joinContentText(m.Content)
			}
			continue
		case "tool":
			msgs = append(msgs, map[string]any{"role": "user", "content": []any{map[string]any{
				"type": "tool_result", "tool_use_id": m.ToolCallID, "content": joinContentText(m.Content),
			}}})
			continue
		}
		role := m.Role
		if role != "assistant" {
			role = "user"
		}
		var blocks []any
		for _, c := range m.Content {
			switch c.Type {
			case "text":
				if c.Text != "" {
					blocks = append(blocks, withCache(map[string]any{"type": "text", "text": c.Text}, c.CacheControl))
				}
			case "image":
				var src map[string]any
				if c.ImageB64 != "" {
					mt := c.MediaType
					if mt == "" {
						mt = "image/png"
					}
					src = map[string]any{"type": "base64", "media_type": mt, "data": c.ImageB64}
				} else if strings.HasPrefix(c.ImageURL, "data:") {
					mt, data := splitDataURL(c.ImageURL)
					src = map[string]any{"type": "base64", "media_type": mt, "data": data}
				} else {
					src = map[string]any{"type": "url", "url": c.ImageURL}
				}
				blocks = append(blocks, map[string]any{"type": "image", "source": src})
			case "thinking", "redacted_thinking":
				if c.Signature != "" {
					blocks = append(blocks, map[string]any{"type": "thinking", "thinking": c.Thinking, "signature": c.Signature})
				} else if c.Thinking != "" {
					warnings = append(warnings, "a thinking block without a signature was omitted: Anthropic rejects unsigned thinking blocks")
				}
			case "tool_use":
				blocks = append(blocks, map[string]any{"type": "tool_use", "id": c.ToolCallID, "name": c.ToolName, "input": toolInputObject(c.ToolInput)})
			}
		}
		if m.Role == "assistant" {
			for _, tc := range m.ToolCalls {
				blocks = append(blocks, map[string]any{"type": "tool_use", "id": tc.ID, "name": tc.Name, "input": toolInputObject(tc.Arguments)})
			}
		}
		if len(blocks) == 0 {
			blocks = append(blocks, map[string]any{"type": "text", "text": ""})
		}
		msgs = append(msgs, map[string]any{"role": role, "content": blocks})
	}
	out["messages"] = msgs
	if len(r.Tools) > 0 {
		tools := make([]any, 0, len(r.Tools))
		for _, t := range r.Tools {
			schema := t.InputSchema
			if len(schema) == 0 {
				schema = json.RawMessage(`{"type":"object","properties":{}}`)
			}
			tools = append(tools, map[string]any{"name": t.Name, "description": t.Description, "input_schema": schema})
		}
		out["tools"] = tools
	}
	if r.HasCacheMarkers {
		warnings = append(warnings, "cache_control markers on OpenAI parts cannot always be carried; any that survived are visible in the translated body")
	}
	b, err := json.Marshal(out)
	return b, warnings, err
}

func withCache(m map[string]any, cc map[string]any) map[string]any {
	if len(cc) > 0 {
		m["cache_control"] = cc
	}
	return m
}

func rawJSON(raw json.RawMessage) any {
	if len(raw) == 0 {
		return map[string]any{}
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return map[string]any{}
	}
	return v
}

// toolInputObject, araç çağrısı argümanını Anthropic'in beklediği nesneye çevirir.
// OpenAI "arguments" değerini JSON içeren bir string olarak gönderir; string
// ise önce çözülür, sonra içeriği JSON olarak okunur. Geçersiz metin
// sessizce atılmaz: {"_raw": metin} olarak taşınır.
func toolInputObject(raw json.RawMessage) any {
	if len(bytes.TrimSpace(raw)) == 0 {
		return map[string]any{}
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if strings.TrimSpace(s) == "" {
			return map[string]any{}
		}
		var v any
		if err := json.Unmarshal([]byte(s), &v); err != nil {
			return map[string]any{"_raw": s}
		}
		if obj, ok := v.(map[string]any); ok {
			return obj
		}
		return map[string]any{"_raw": s}
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return map[string]any{"_raw": string(raw)}
	}
	if obj, ok := v.(map[string]any); ok {
		return obj
	}
	return map[string]any{"_raw": string(raw)}
}

func splitDataURL(s string) (string, string) {
	s = strings.TrimPrefix(s, "data:")
	parts := strings.SplitN(s, ",", 2)
	if len(parts) != 2 {
		return "image/png", s
	}
	mt := strings.TrimSuffix(parts[0], ";base64")
	return mt, parts[1]
}

// --- Responses / Gemini inbound -> OpenAI chat (stage 3) -----------------

func responsesToOpenAI(r *core.ChatRequest, model string) ([]byte, []string, error) {
	var warnings []string
	out := map[string]any{"model": model, "messages": []any{}, "stream": r.Stream}
	if r.MaxTokens > 0 {
		out["max_tokens"] = r.MaxTokens
	}
	if r.Temperature != nil {
		out["temperature"] = *r.Temperature
	}
	if raw := topLevelMap(r.Raw); raw != nil {
		if v, ok := raw["top_p"]; ok {
			out["top_p"] = v
		}
		if v, ok := raw["stop_sequences"]; ok {
			out["stop"] = v
		}
		if v, ok := raw["tool_choice"]; ok {
			out["tool_choice"] = responsesToolChoice(v)
		}
		if v, ok := raw["metadata"]; ok {
			var md map[string]any
			if json.Unmarshal(v, &md) == nil {
				if uid, ok := md["user_id"].(string); ok {
					out["user"] = uid
				}
			}
		}
	}
	var msgs []any
	if r.System != "" {
		msgs = append(msgs, map[string]any{"role": "system", "content": r.System})
	}
	for _, m := range r.Messages {
		if m.Role == "tool" {
			var sb strings.Builder
			for _, c := range m.Content {
				if c.Type == "tool_result" {
					sb.WriteString(toolResultText(c.ToolResult))
				} else if c.Type == "text" {
					sb.WriteString(c.Text)
				}
			}
			msgs = append(msgs, map[string]any{"role": "tool", "tool_call_id": m.ToolCallID, "content": sb.String()})
			continue
		}
		if len(m.ToolCalls) > 0 {
			msg := map[string]any{"role": "assistant", "content": nil}
			if t := joinContentText(m.Content); t != "" {
				msg["content"] = t
			}
			calls := make([]any, 0, len(m.ToolCalls))
			for _, tc := range m.ToolCalls {
				calls = append(calls, map[string]any{"id": tc.ID, "type": "function",
					"function": map[string]any{"name": tc.Name, "arguments": jsonString(tc.Arguments)}})
			}
			msg["tool_calls"] = calls
			msgs = append(msgs, msg)
			continue
		}
		msg := map[string]any{"role": m.Role, "content": joinContentText(m.Content)}
		var imgs []any
		for _, c := range m.Content {
			if c.Type == "image" {
				url := c.ImageURL
				if url == "" && c.ImageB64 != "" {
					url = "data:" + c.MediaType + ";base64," + c.ImageB64
				}
				imgs = append(imgs, map[string]any{"type": "image_url", "image_url": map[string]any{"url": url}})
			}
		}
		if len(imgs) > 0 {
			content := []any{map[string]any{"type": "text", "text": joinContentText(m.Content)}}
			content = append(content, imgs...)
			msg["content"] = content
		}
		msgs = append(msgs, msg)
	}
	out["messages"] = msgs
	if len(r.Tools) > 0 {
		warnings = append(warnings, "Responses tools are mapped to OpenAI function tools")
		var tools []any
		for _, t := range r.Tools {
			tools = append(tools, map[string]any{"type": "function", "function": map[string]any{
				"name": t.Name, "description": t.Description, "parameters": rawJSON(t.InputSchema),
			}})
		}
		out["tools"] = tools
	}
	b, err := json.Marshal(out)
	return b, warnings, err
}

func geminiToOpenAI(r *core.ChatRequest, model string) ([]byte, []string, error) {
	var warnings []string
	out := map[string]any{"model": model, "messages": []any{}, "stream": r.Stream}
	if r.MaxTokens > 0 {
		out["max_tokens"] = r.MaxTokens
	}
	if r.Temperature != nil {
		out["temperature"] = *r.Temperature
	}
	if raw := topLevelMap(r.Raw); raw != nil {
		if v, ok := raw["top_p"]; ok {
			out["top_p"] = v
		}
		if v, ok := raw["stop_sequences"]; ok {
			out["stop"] = v
		}
		if v, ok := raw["tool_choice"]; ok {
			out["tool_choice"] = anthropicToolChoice(v)
		}
		if v, ok := raw["metadata"]; ok {
			var md map[string]any
			if json.Unmarshal(v, &md) == nil {
				if uid, ok := md["user_id"].(string); ok {
					out["user"] = uid
				}
			}
		}
	}
	var msgs []any
	if r.System != "" {
		msgs = append(msgs, map[string]any{"role": "system", "content": r.System})
	}
	for _, m := range r.Messages {
		var parts []any
		var text strings.Builder
		var toolCalls []any
		for _, c := range m.Content {
			switch c.Type {
			case "text":
				text.WriteString(c.Text)
			case "image":
				url := c.ImageURL
				if url == "" && c.ImageB64 != "" {
					url = "data:" + c.MediaType + ";base64," + c.ImageB64
				}
				parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]any{"url": url}})
			case "tool_use":
				toolCalls = append(toolCalls, map[string]any{"id": firstNonEmpty(c.ToolCallID, "call_"+c.ToolName), "type": "function",
					"function": map[string]any{"name": c.ToolName, "arguments": jsonString(c.ToolInput)}})
			case "tool_result":
				msgs = append(msgs, map[string]any{"role": "tool", "tool_call_id": firstNonEmpty(c.ToolCallID, "call_"+c.ToolName), "content": toolResultText(c.ToolResult)})
			}
		}
		if m.Role == "assistant" {
			msg := map[string]any{"role": "assistant", "content": text.String()}
			if len(toolCalls) > 0 {
				msg["tool_calls"] = toolCalls
			}
			msgs = append(msgs, msg)
			continue
		}
		if text.Len() > 0 || len(parts) > 0 {
			if len(parts) == 0 {
				msgs = append(msgs, map[string]any{"role": "user", "content": text.String()})
			} else {
				c := []any{map[string]any{"type": "text", "text": text.String()}}
				msgs = append(msgs, map[string]any{"role": "user", "content": append(c, parts...)})
			}
		}
	}
	out["messages"] = msgs
	if len(r.Tools) > 0 {
		warnings = append(warnings, "Gemini function declarations are mapped to OpenAI tools")
		var tools []any
		for _, t := range r.Tools {
			tools = append(tools, map[string]any{"type": "function", "function": map[string]any{
				"name": t.Name, "description": t.Description, "parameters": rawJSON(t.InputSchema),
			}})
		}
		out["tools"] = tools
	}
	b, err := json.Marshal(out)
	return b, warnings, err
}

// --- Response shape translation ----------------------------------------

// TranslateResponse converts a complete (non-streaming) body from the upstream
// format to the caller's inbound format.
func TranslateResponse(upstreamFormat, inboundFormat string, body []byte, model string) ([]byte, error) {
	if upstreamFormat == inboundFormat {
		return body, nil
	}
	if upstreamFormat == core.FormatOpenAI && inboundFormat == core.FormatAnthropic {
		return openAIResponseToAnthropic(body, model)
	}
	if upstreamFormat == core.FormatAnthropic && inboundFormat == core.FormatOpenAI {
		return anthropicResponseToOpenAI(body, model)
	}
	if upstreamFormat == core.FormatOpenAI && inboundFormat == core.FormatResponses {
		return openAIResponseToResponses(body, model)
	}
	if upstreamFormat == core.FormatAnthropic && inboundFormat == core.FormatResponses {
		b, err := anthropicResponseToOpenAI(body, model)
		if err != nil {
			return nil, err
		}
		return openAIResponseToResponses(b, model)
	}
	if upstreamFormat == core.FormatOpenAI && inboundFormat == core.FormatGemini {
		return openAIResponseToGemini(body, model)
	}
	return nil, fmt.Errorf("response translation %s -> %s is not available", upstreamFormat, inboundFormat)
}

func openAIResponseToAnthropic(body []byte, model string) ([]byte, error) {
	var in struct {
		ID      string `json:"id"`
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content          any    `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
				ToolCalls        []struct {
					ID       string `json:"id"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			PromptTokens        int64 `json:"prompt_tokens"`
			CompletionTokens    int64 `json:"completion_tokens"`
			PromptTokensDetails struct {
				CachedTokens int64 `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
		} `json:"usage"`
		Error any `json:"error"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return nil, err
	}
	if in.Error != nil {
		return body, nil
	}
	blocks := []any{}
	if len(in.Choices) > 0 {
		m := in.Choices[0].Message
		if m.ReasoningContent != "" {
			blocks = append(blocks, map[string]any{"type": "thinking", "thinking": m.ReasoningContent, "signature": ""})
		}
		if s, ok := m.Content.(string); ok && s != "" {
			blocks = append(blocks, map[string]any{"type": "text", "text": s})
		}
		for _, tc := range m.ToolCalls {
			var input any = map[string]any{}
			if strings.TrimSpace(tc.Function.Arguments) != "" {
				if err := json.Unmarshal([]byte(tc.Function.Arguments), &input); err != nil {
					input = map[string]any{"_raw": tc.Function.Arguments}
				}
			}
			blocks = append(blocks, map[string]any{"type": "tool_use", "id": tc.ID, "name": tc.Function.Name, "input": input})
		}
	}
	if len(blocks) == 0 {
		blocks = append(blocks, map[string]any{"type": "text", "text": ""})
	}
	stop := "end_turn"
	if len(in.Choices) > 0 {
		switch in.Choices[0].FinishReason {
		case "length":
			stop = "max_tokens"
		case "tool_calls", "function_call":
			stop = "tool_use"
		case "content_filter":
			stop = "refusal"
		}
		if stop == "end_turn" && len(in.Choices[0].Message.ToolCalls) > 0 {
			stop = "tool_use"
		}
	}
	cached := in.Usage.PromptTokensDetails.CachedTokens
	uncached := in.Usage.PromptTokens - cached
	if uncached < 0 {
		uncached = 0
	}
	out := map[string]any{
		"id":          "msg_" + in.ID,
		"type":        "message",
		"role":        "assistant",
		"model":       firstNonEmpty(in.Model, model),
		"content":     blocks,
		"stop_reason": stop,
		"usage": map[string]any{
			"input_tokens":                uncached,
			"output_tokens":               in.Usage.CompletionTokens,
			"cache_read_input_tokens":     cached,
			"cache_creation_input_tokens": 0,
		},
	}
	return json.Marshal(out)
}

func anthropicResponseToOpenAI(body []byte, model string) ([]byte, error) {
	var in struct {
		ID      string `json:"id"`
		Model   string `json:"model"`
		Content []struct {
			Type     string          `json:"type"`
			Text     string          `json:"text"`
			Thinking string          `json:"thinking"`
			ID       string          `json:"id"`
			Name     string          `json:"name"`
			Input    json.RawMessage `json:"input"`
		} `json:"content"`
		StopReason string `json:"stop_reason"`
		Usage      struct {
			InputTokens              int64 `json:"input_tokens"`
			OutputTokens             int64 `json:"output_tokens"`
			CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
			CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
		} `json:"usage"`
		Error any `json:"error"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return nil, err
	}
	if in.Error != nil {
		return body, nil
	}
	var text, reasoning strings.Builder
	var calls []any
	for _, c := range in.Content {
		switch c.Type {
		case "text":
			text.WriteString(c.Text)
		case "thinking":
			reasoning.WriteString(c.Thinking)
		case "tool_use":
			calls = append(calls, map[string]any{
				"id": c.ID, "type": "function",
				"function": map[string]any{"name": c.Name, "arguments": string(c.Input)},
			})
		}
	}
	finish := "stop"
	switch in.StopReason {
	case "max_tokens":
		finish = "length"
	case "tool_use":
		finish = "tool_calls"
	case "refusal":
		finish = "content_filter"
	}
	msg := map[string]any{"role": "assistant", "content": text.String()}
	if reasoning.Len() > 0 {
		msg["reasoning_content"] = reasoning.String()
	}
	if len(calls) > 0 {
		msg["tool_calls"] = calls
	}
	out := map[string]any{
		"id":      "chatcmpl-" + in.ID,
		"object":  "chat.completion",
		"created": 0,
		"model":   firstNonEmpty(in.Model, model),
		"choices": []any{map[string]any{"index": 0, "message": msg, "finish_reason": finish}},
		"usage": map[string]any{
			"prompt_tokens":     in.Usage.InputTokens + in.Usage.CacheReadInputTokens + in.Usage.CacheCreationInputTokens,
			"completion_tokens": in.Usage.OutputTokens,
			"total_tokens":      in.Usage.InputTokens + in.Usage.CacheReadInputTokens + in.Usage.CacheCreationInputTokens + in.Usage.OutputTokens,
			"prompt_tokens_details": map[string]any{
				"cached_tokens": in.Usage.CacheReadInputTokens,
			},
		},
	}
	return json.Marshal(out)
}

func openAIResponseToResponses(body []byte, model string) ([]byte, error) {
	var in struct {
		ID      string `json:"id"`
		Model   string `json:"model"`
		Created int64  `json:"created"`
		Choices []struct {
			Message struct {
				Content   any `json:"content"`
				ToolCalls []struct {
					ID       string `json:"id"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int64 `json:"prompt_tokens"`
			CompletionTokens int64 `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return nil, err
	}
	var output []any
	if len(in.Choices) > 0 {
		if s, ok := in.Choices[0].Message.Content.(string); ok && s != "" {
			output = append(output, map[string]any{"type": "message", "id": "msg_" + in.ID, "role": "assistant", "status": "completed",
				"content": []any{map[string]any{"type": "output_text", "text": s, "annotations": []any{}}}})
		}
		for _, tc := range in.Choices[0].Message.ToolCalls {
			output = append(output, map[string]any{"type": "function_call", "id": tc.ID, "call_id": tc.ID,
				"name": tc.Function.Name, "arguments": tc.Function.Arguments})
		}
	}
	out := map[string]any{
		"id": "resp_" + in.ID, "object": "response", "created_at": in.Created,
		"status": "completed", "model": firstNonEmpty(in.Model, model), "output": output,
		"usage": map[string]any{"input_tokens": in.Usage.PromptTokens, "output_tokens": in.Usage.CompletionTokens},
	}
	return json.Marshal(out)
}

func openAIResponseToGemini(body []byte, model string) ([]byte, error) {
	var in struct {
		Choices []struct {
			Message struct {
				Content   any `json:"content"`
				ToolCalls []struct {
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int64 `json:"prompt_tokens"`
			CompletionTokens int64 `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return nil, err
	}
	var parts []any
	if len(in.Choices) > 0 {
		if s, ok := in.Choices[0].Message.Content.(string); ok && s != "" {
			parts = append(parts, map[string]any{"text": s})
		}
		for _, tc := range in.Choices[0].Message.ToolCalls {
			parts = append(parts, map[string]any{"functionCall": map[string]any{"name": tc.Function.Name, "args": geminiArgs(tc.Function.Arguments)}})
		}
	}
	out := map[string]any{
		"candidates":    []any{map[string]any{"content": map[string]any{"role": "model", "parts": parts}, "finishReason": "STOP"}},
		"usageMetadata": map[string]any{"promptTokenCount": in.Usage.PromptTokens, "candidatesTokenCount": in.Usage.CompletionTokens},
		"modelVersion":  model,
	}
	return json.Marshal(out)
}

// geminiArgs, boş/geçersiz argüman metnini {} yapar; Marshal hatası olmaz.
func geminiArgs(s string) json.RawMessage {
	if strings.TrimSpace(s) == "" || !json.Valid([]byte(s)) {
		return json.RawMessage(`{}`)
	}
	return json.RawMessage(s)
}

// responsesToolChoice, Responses tool_choice değerini OpenAI chat biçimine
// bozmadan geçirir; düz {type:function,name} biçimi iç içe forma çevrilir.
func responsesToolChoice(raw json.RawMessage) any {
	var v struct {
		Type     string `json:"type"`
		Name     string `json:"name"`
		Function *struct {
			Name string `json:"name"`
		} `json:"function"`
	}
	if json.Unmarshal(raw, &v) == nil && v.Type == "function" && v.Function == nil && v.Name != "" {
		return map[string]any{"type": "function", "function": map[string]any{"name": v.Name}}
	}
	return raw
}

// helper used by the pricing estimator
func ParseInt(v any) int64 {
	switch x := v.(type) {
	case float64:
		return int64(x)
	case json.Number:
		n, _ := strconv.ParseInt(string(x), 10, 64)
		return n
	case int64:
		return x
	case int:
		return int64(x)
	}
	return 0
}

var _ = bytes.MinRead

// AddEmptyReasoningContent, OpenAI biçimli gövdede reasoning_content'i olmayan her asistan
// mesajına boş bir değer ekler (düşünen modeller alanın varlığını ister).
func AddEmptyReasoningContent(body []byte) ([]byte, bool) {
	var req map[string]json.RawMessage
	if json.Unmarshal(body, &req) != nil {
		return body, false
	}
	var msgs []map[string]json.RawMessage
	if json.Unmarshal(req["messages"], &msgs) != nil {
		return body, false
	}
	changed := false
	for _, m := range msgs {
		var role string
		_ = json.Unmarshal(m["role"], &role)
		if _, has := m["reasoning_content"]; role == "assistant" && !has {
			m["reasoning_content"] = json.RawMessage(`""`)
			changed = true
		}
	}
	if !changed {
		return body, false
	}
	nm, err := json.Marshal(msgs)
	if err != nil {
		return body, false
	}
	req["messages"] = nm
	out, err := json.Marshal(req)
	if err != nil {
		return body, false
	}
	return out, true
}
