package codec

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/tekinaltun/llm-router/internal/core"
)

// Parse detects and parses the inbound format. It never mutates raw.
func Parse(format string, raw []byte, headers map[string]string) (*core.ChatRequest, error) {
	switch format {
	case core.FormatOpenAI:
		return parseOpenAI(raw, headers)
	case core.FormatAnthropic:
		return parseAnthropic(raw, headers)
	case core.FormatResponses:
		return parseResponses(raw, headers)
	case core.FormatGemini:
		return parseGemini(raw, headers)
	}
	return nil, fmt.Errorf("unsupported format %q", format)
}

func header(h map[string]string, k string) string {
	for kk, v := range h {
		if strings.EqualFold(kk, k) {
			return v
		}
	}
	return ""
}

func applyHints(r *core.ChatRequest, h map[string]string) {
	r.SessionHint = firstNonEmpty(header(h, "X-LLM-Session-Id"), header(h, "X-Session-Id"), header(h, "X-Claude-Code-Session-Id"))
	r.TaskHint = header(h, "X-LLM-Task")
	r.TierHint = header(h, "X-LLM-Tier")
	r.ModelHint = header(h, "X-LLM-Model")
	switch r.TaskHint {
	case core.TaskDefault, core.TaskBackground, core.TaskDeepThinking, core.TaskLongContext, core.TaskWebSearch:
	default:
		r.TaskHint = ""
	}
	switch r.TierHint {
	case core.TierEconomy, core.TierBalanced, core.TierBest:
	default:
		r.TierHint = ""
	}
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

type openAIRequest struct {
	Model               string          `json:"model"`
	Stream              bool            `json:"stream"`
	Messages            []openAIMessage `json:"messages"`
	Tools               []openAITool    `json:"tools"`
	MaxTokens           int64           `json:"max_tokens"`
	MaxCompletionTokens int64           `json:"max_completion_tokens"`
	Temperature         *float64        `json:"temperature"`
	System              json.RawMessage `json:"system,omitempty"`
	User                string          `json:"user,omitempty"`
	Metadata            map[string]any  `json:"metadata,omitempty"`
	ReasoningEffort     string          `json:"reasoning_effort,omitempty"`
	ServiceTier         string          `json:"service_tier,omitempty"`
}

type openAIMessage struct {
	Role               string           `json:"role"`
	Content            json.RawMessage  `json:"content"`
	Name               string           `json:"name,omitempty"`
	ToolCalls          []openAIToolCall `json:"tool_calls,omitempty"`
	ToolCallID         string           `json:"tool_call_id,omitempty"`
	ReasoningContent   string           `json:"reasoning_content,omitempty"`
	ReasoningSignature string           `json:"reasoning_signature,omitempty"`
}

type openAIToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	} `json:"function"`
}

type openAITool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Parameters  json.RawMessage `json:"parameters"`
	} `json:"function"`
}

func parseOpenAI(raw []byte, h map[string]string) (*core.ChatRequest, error) {
	var req openAIRequest
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	if err := dec.Decode(&req); err != nil {
		return nil, fmt.Errorf("invalid OpenAI JSON: %w", err)
	}
	r := &core.ChatRequest{Format: core.FormatOpenAI, Model: req.Model, Raw: raw, Stream: req.Stream}
	applyHints(r, h)
	r.UserID = req.User
	r.MaxTokens = req.MaxTokens
	if req.MaxCompletionTokens > 0 {
		r.MaxTokens = req.MaxCompletionTokens
	}
	r.Temperature = req.Temperature
	if len(req.Messages) == 0 && len(req.System) > 0 {
		// Some clients send a separate system field.
		req.Messages = append([]openAIMessage{{Role: "system", Content: req.System}}, req.Messages...)
	}
	for _, msg := range req.Messages {
		m, err := convertOpenAIMessage(msg)
		if err != nil {
			return nil, err
		}
		if m.Role == "system" || m.Role == "developer" {
			// Tüm system/developer mesajları sırayla, boş satırla birleşir.
			if t := joinContentText(m.Content); t != "" {
				if r.System != "" {
					r.System += "\n\n"
				}
				r.System += t
			}
		}
		r.Messages = append(r.Messages, m)
	}
	for _, t := range req.Tools {
		r.Tools = append(r.Tools, core.Tool{
			Name: t.Function.Name, Description: t.Function.Description,
			InputSchema: t.Function.Parameters,
		})
	}
	r.ToolCount = len(r.Tools)
	r.EstTokens = Estimate(raw, r)
	if req.ReasoningEffort != "" {
		r.Needs = append(r.Needs, core.CapThinking)
	}
	deriveNeeds(r)
	return r, nil
}

func convertOpenAIMessage(msg openAIMessage) (core.Message, error) {
	m := core.Message{
		Role: msg.Role, Name: msg.Name, ToolCallID: msg.ToolCallID,
	}
	if msg.ReasoningContent != "" {
		m.Content = append(m.Content, core.Content{
			Type: "thinking", Thinking: msg.ReasoningContent, Signature: msg.ReasoningSignature,
		})
	}
	if len(msg.Content) > 0 && string(msg.Content) != "null" {
		var s string
		if err := json.Unmarshal(msg.Content, &s); err == nil {
			if s != "" {
				m.Content = append(m.Content, core.Content{Type: "text", Text: s})
			}
		} else {
			var parts []map[string]json.RawMessage
			if err := json.Unmarshal(msg.Content, &parts); err != nil {
				return m, fmt.Errorf("invalid OpenAI content: %w", err)
			}
			for _, p := range parts {
				var typ string
				_ = json.Unmarshal(p["type"], &typ)
				switch typ {
				case "text", "input_text", "output_text":
					var txt string
					_ = json.Unmarshal(p["text"], &txt)
					c := core.Content{Type: "text", Text: txt, Raw: rawAt(p)}
					if cc, ok := p["cache_control"]; ok {
						_ = json.Unmarshal(cc, &c.CacheControl)
					}
					m.Content = append(m.Content, c)
				case "image_url", "input_image":
					c := core.Content{Type: "image", Raw: rawAt(p)}
					var obj struct {
						URL string `json:"url"`
					}
					_ = json.Unmarshal(p["image_url"], &obj)
					if obj.URL == "" {
						_ = json.Unmarshal(p["url"], &obj.URL)
					}
					c.ImageURL = obj.URL
					m.Content = append(m.Content, c)
				case "thinking", "reasoning":
					c := core.Content{Type: "thinking", Raw: rawAt(p)}
					_ = json.Unmarshal(p["thinking"], &c.Thinking)
					if c.Thinking == "" {
						_ = json.Unmarshal(p["text"], &c.Thinking)
					}
					_ = json.Unmarshal(p["signature"], &c.Signature)
					m.Content = append(m.Content, c)
				default:
					// Preserve unknown blocks verbatim for cache/thinking
					// round-trips instead of silently dropping them.
					m.Content = append(m.Content, core.Content{Type: typ, Raw: rawAt(p)})
				}
			}
		}
	}
	for _, tc := range msg.ToolCalls {
		m.ToolCalls = append(m.ToolCalls, core.ToolCall{
			ID: tc.ID, Name: tc.Function.Name, Arguments: tc.Function.Arguments,
		})
	}
	return m, nil
}

func rawAt(m map[string]json.RawMessage) json.RawMessage {
	if m == nil {
		return nil
	}
	b, _ := json.Marshal(m)
	return b
}

type anthropicRequest struct {
	Model       string             `json:"model"`
	Stream      bool               `json:"stream"`
	System      json.RawMessage    `json:"system"`
	Messages    []anthropicMessage `json:"messages"`
	Tools       []anthropicTool    `json:"tools"`
	MaxTokens   int64              `json:"max_tokens"`
	Temperature *float64           `json:"temperature"`
	Metadata    map[string]any     `json:"metadata"`
	Thinking    *struct {
		Type         string `json:"type"`
		BudgetTokens int64  `json:"budget_tokens"`
	} `json:"thinking,omitempty"`
}

type anthropicMessage struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

type anthropicTool struct {
	Type         string          `json:"type,omitempty"`
	Name         string          `json:"name"`
	Description  string          `json:"description"`
	InputSchema  json.RawMessage `json:"input_schema"`
	CacheControl map[string]any  `json:"cache_control,omitempty"`
}

func parseAnthropic(raw []byte, h map[string]string) (*core.ChatRequest, error) {
	var req anthropicRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, fmt.Errorf("invalid Anthropic JSON: %w", err)
	}
	r := &core.ChatRequest{Format: core.FormatAnthropic, Model: req.Model, Raw: raw, Stream: req.Stream}
	applyHints(r, h)
	if uid, ok := req.Metadata["user_id"].(string); ok {
		r.UserID = uid
	}
	r.MaxTokens = req.MaxTokens
	r.Temperature = req.Temperature
	if len(req.System) > 0 {
		var s string
		if err := json.Unmarshal(req.System, &s); err == nil {
			r.System = s
		} else {
			var parts []map[string]json.RawMessage
			if err := json.Unmarshal(req.System, &parts); err == nil {
				var sb strings.Builder
				for _, p := range parts {
					var typ, txt string
					_ = json.Unmarshal(p["type"], &typ)
					if typ == "text" {
						_ = json.Unmarshal(p["text"], &txt)
						// Bloklar arasında boş satır bırak, yapıştırma.
						if sb.Len() > 0 {
							sb.WriteString("\n\n")
						}
						sb.WriteString(txt)
					}
					if cc, ok := p["cache_control"]; ok {
						r.HasCacheMarkers = true
						_ = cc
					}
				}
				r.System = sb.String()
			}
		}
		if len(req.System) > 0 && strings.Contains(string(req.System), "cache_control") {
			r.HasCacheMarkers = true
		}
	}
	for _, msg := range req.Messages {
		m := core.Message{Role: msg.Role}
		var s string
		if err := json.Unmarshal(msg.Content, &s); err == nil {
			m.Content = append(m.Content, core.Content{Type: "text", Text: s})
		} else {
			var parts []map[string]json.RawMessage
			if err := json.Unmarshal(msg.Content, &parts); err != nil {
				return nil, fmt.Errorf("invalid Anthropic content: %w", err)
			}
			for _, p := range parts {
				var typ string
				_ = json.Unmarshal(p["type"], &typ)
				c := core.Content{Type: typ, Raw: rawAt(p)}
				if cc, ok := p["cache_control"]; ok {
					_ = json.Unmarshal(cc, &c.CacheControl)
					r.HasCacheMarkers = true
				}
				switch typ {
				case "text":
					_ = json.Unmarshal(p["text"], &c.Text)
				case "thinking":
					_ = json.Unmarshal(p["thinking"], &c.Thinking)
					_ = json.Unmarshal(p["signature"], &c.Signature)
				case "redacted_thinking":
					_ = json.Unmarshal(p["data"], &c.Thinking)
				case "image":
					var src struct {
						Type      string `json:"type"`
						MediaType string `json:"media_type"`
						Data      string `json:"data"`
						URL       string `json:"url"`
					}
					_ = json.Unmarshal(p["source"], &src)
					c.MediaType = src.MediaType
					if src.Type == "base64" {
						c.ImageB64 = src.Data
					} else {
						c.ImageURL = src.URL
					}
				case "tool_use":
					_ = json.Unmarshal(p["id"], &c.ToolCallID)
					_ = json.Unmarshal(p["name"], &c.ToolName)
					c.ToolInput = p["input"]
				case "tool_result":
					_ = json.Unmarshal(p["tool_use_id"], &c.ToolCallID)
					c.ToolResult = p["content"]
				case "document":
					// Preserve documents verbatim.
				}
				m.Content = append(m.Content, c)
			}
		}
		r.Messages = append(r.Messages, m)
	}
	for _, t := range req.Tools {
		r.Tools = append(r.Tools, core.Tool{Name: t.Name, Description: t.Description, InputSchema: t.InputSchema})
	}
	r.ToolCount = len(r.Tools)
	if req.Thinking != nil && req.Thinking.Type != "" {
		r.Needs = append(r.Needs, core.CapThinking)
	}
	r.EstTokens = Estimate(raw, r)
	deriveNeeds(r)
	return r, nil
}

func joinContentText(parts []core.Content) string {
	var sb strings.Builder
	for _, p := range parts {
		if p.Type == "text" {
			sb.WriteString(p.Text)
		}
	}
	return sb.String()
}

// MediaKind, içerik parçasının türünden gereken girdi yeteneğini döndürür
// (audio, video, pdf); görsel, metin ve bilinmeyen türler için "".
func MediaKind(contentType string) string {
	switch contentType {
	case "audio", "input_audio":
		return core.CapAudio
	case "video", "video_url", "input_video":
		return core.CapVideo
	case "document", "file", "input_file":
		return core.CapPDF
	}
	return ""
}

// geminiMediaType, Gemini inlineData/fileData MIME türünden içerik türünü
// seçer: audio/*, video/*, application/pdf ayrı; geri kalanı (boş dahil) görsel.
func geminiMediaType(mime string) string {
	m := strings.ToLower(mime)
	switch {
	case strings.HasPrefix(m, "audio/"):
		return "audio"
	case strings.HasPrefix(m, "video/"):
		return "video"
	case m == "application/pdf":
		return "document"
	}
	return "image"
}

func deriveNeeds(r *core.ChatRequest) {
	if r.ToolCount > 0 {
		r.Needs = append(r.Needs, core.CapTools)
	}
	seen := map[string]bool{}
	for _, m := range r.Messages {
		for _, c := range m.Content {
			if c.Type == "image" {
				r.ImageCount++
			}
			if k := MediaKind(c.Type); k != "" && !seen[k] {
				seen[k] = true
				r.Needs = append(r.Needs, k)
			}
		}
	}
	if r.ImageCount > 0 {
		r.Needs = append(r.Needs, core.CapVision)
	}
	if r.EstTokens > 100_000 {
		r.Needs = append(r.Needs, core.CapLong)
	}
}

// Estimate is deliberately provider-neutral and cheap: runes/4, tool JSON and
// images counted separately. It is only used for pre-flight budgets; final
// costs always come from provider usage.
func Estimate(raw []byte, r *core.ChatRequest) int64 {
	var chars int64
	for _, m := range r.Messages {
		for _, c := range m.Content {
			switch c.Type {
			case "text":
				chars += int64(utf8.RuneCountInString(c.Text))
			case "thinking":
				chars += int64(utf8.RuneCountInString(c.Thinking))
			case "tool_use":
				chars += int64(len(c.ToolInput))
			case "tool_result":
				chars += int64(len(c.ToolResult))
			case "image":
				chars += 4000 // roughly 1000 tokens
			}
		}
	}
	chars += int64(utf8.RuneCountInString(r.System))
	for _, t := range r.Tools {
		chars += int64(len(t.InputSchema)) + int64(utf8.RuneCountInString(t.Name+t.Description))
	}
	// Fall back to body size when the message parser saw no text at all
	// (e.g. an unknown client shape) so budgets still see something.
	if chars < 8 && len(raw) > 0 {
		chars = int64(len(raw))
	}
	n := chars / 4
	if n < 1 {
		n = 1
	}
	return n
}

// --- Responses API (stage 3) -------------------------------------------

type responsesRequest struct {
	Model        string          `json:"model"`
	Stream       bool            `json:"stream"`
	Instructions string          `json:"instructions"`
	Input        json.RawMessage `json:"input"`
	Tools        []struct {
		Type        string          `json:"type"`
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Parameters  json.RawMessage `json:"parameters"`
	} `json:"tools"`
	MaxOutputTokens int64    `json:"max_output_tokens"`
	Temperature     *float64 `json:"temperature"`
}

func parseResponses(raw []byte, h map[string]string) (*core.ChatRequest, error) {
	var req responsesRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, fmt.Errorf("invalid Responses JSON: %w", err)
	}
	r := &core.ChatRequest{Format: core.FormatResponses, Model: req.Model, Raw: raw, Stream: req.Stream}
	applyHints(r, h)
	r.MaxTokens = req.MaxOutputTokens
	r.Temperature = req.Temperature
	r.System = req.Instructions
	var s string
	if err := json.Unmarshal(req.Input, &s); err == nil {
		r.Messages = append(r.Messages, core.Message{Role: "user", Content: []core.Content{{Type: "text", Text: s}}})
	} else {
		var items []struct {
			Type      string          `json:"type"`
			Role      string          `json:"role"`
			Content   json.RawMessage `json:"content"`
			CallID    string          `json:"call_id"`
			Output    json.RawMessage `json:"output"`
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Input, &items); err == nil {
			for _, it := range items {
				if it.Type == "function_call_output" {
					r.Messages = append(r.Messages, core.Message{Role: "tool", ToolCallID: it.CallID, Content: []core.Content{{Type: "tool_result", ToolCallID: it.CallID, ToolResult: it.Output}}})
					continue
				}
				if it.Type == "function_call" {
					// Önceki asistan mesajına eklenir; yoksa yeni asistan mesajı açılır.
					tc := core.ToolCall{ID: it.CallID, Name: it.Name, Arguments: it.Arguments}
					if n := len(r.Messages); n > 0 && r.Messages[n-1].Role == "assistant" {
						r.Messages[n-1].ToolCalls = append(r.Messages[n-1].ToolCalls, tc)
					} else {
						r.Messages = append(r.Messages, core.Message{Role: "assistant", ToolCalls: []core.ToolCall{tc}})
					}
					continue
				}
				m := core.Message{Role: it.Role}
				if m.Role == "" {
					m.Role = "user"
				}
				var text string
				if err := json.Unmarshal(it.Content, &text); err == nil {
					m.Content = append(m.Content, core.Content{Type: "text", Text: text})
				} else {
					var parts []map[string]json.RawMessage
					_ = json.Unmarshal(it.Content, &parts)
					for _, p := range parts {
						var typ string
						_ = json.Unmarshal(p["type"], &typ)
						c := core.Content{Type: typ, Raw: rawAt(p)}
						switch typ {
						case "input_text", "output_text", "text":
							_ = json.Unmarshal(p["text"], &c.Text)
							c.Type = "text"
						case "input_image":
							_ = json.Unmarshal(p["image_url"], &c.ImageURL)
							c.Type = "image"
						}
						m.Content = append(m.Content, c)
					}
				}
				if m.Role == "developer" || m.Role == "system" {
					r.System += "\n" + joinContentText(m.Content)
				} else {
					r.Messages = append(r.Messages, m)
				}
			}
		}
	}
	for _, t := range req.Tools {
		r.Tools = append(r.Tools, core.Tool{Name: t.Name, Description: t.Description, InputSchema: t.Parameters})
	}
	r.ToolCount = len(r.Tools)
	r.EstTokens = Estimate(raw, r)
	deriveNeeds(r)
	return r, nil
}

// --- Gemini native (stage 3) --------------------------------------------

type geminiRequest struct {
	Contents []struct {
		Role  string `json:"role"`
		Parts []struct {
			Text       string `json:"text"`
			InlineData *struct {
				MimeType string `json:"mimeType"`
				Data     string `json:"data"`
			} `json:"inlineData"`
			FileData *struct {
				MimeType string `json:"mimeType"`
				FileURI  string `json:"fileUri"`
			} `json:"fileData"`
			FunctionCall *struct {
				Name string          `json:"name"`
				Args json.RawMessage `json:"args"`
			} `json:"functionCall"`
			FunctionResponse *struct {
				Name     string          `json:"name"`
				Response json.RawMessage `json:"response"`
			} `json:"functionResponse"`
		} `json:"parts"`
	} `json:"contents"`
	SystemInstruction struct {
		Parts []struct {
			Text string `json:"text"`
		} `json:"parts"`
	} `json:"systemInstruction"`
	Tools []struct {
		FunctionDeclarations []struct {
			Name        string          `json:"name"`
			Description string          `json:"description"`
			Parameters  json.RawMessage `json:"parameters"`
		} `json:"functionDeclarations"`
	} `json:"tools"`
	GenerationConfig struct {
		MaxOutputTokens int64    `json:"maxOutputTokens"`
		Temperature     *float64 `json:"temperature"`
	} `json:"generationConfig"`
}

func parseGemini(raw []byte, h map[string]string) (*core.ChatRequest, error) {
	var req geminiRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, fmt.Errorf("invalid Gemini JSON: %w", err)
	}
	r := &core.ChatRequest{Format: core.FormatGemini, Raw: raw}
	applyHints(r, h)
	r.MaxTokens = req.GenerationConfig.MaxOutputTokens
	r.Temperature = req.GenerationConfig.Temperature
	for _, p := range req.SystemInstruction.Parts {
		r.System += p.Text
	}
	// Gemini işlev çağrılarında kimlik yoktur: çağrı sırasına göre benzersiz
	// kimlik üretilir ve aynı adlı yanıtlar FIFO ile eşlenir.
	pendingIDs := map[string][]string{}
	callSeq := 0
	for _, c := range req.Contents {
		role := c.Role
		if role == "model" {
			role = "assistant"
		}
		m := core.Message{Role: role}
		for _, p := range c.Parts {
			switch {
			case p.Text != "":
				m.Content = append(m.Content, core.Content{Type: "text", Text: p.Text})
			case p.InlineData != nil:
				m.Content = append(m.Content, core.Content{Type: geminiMediaType(p.InlineData.MimeType), MediaType: p.InlineData.MimeType, ImageB64: p.InlineData.Data})
			case p.FileData != nil:
				m.Content = append(m.Content, core.Content{Type: geminiMediaType(p.FileData.MimeType), MediaType: p.FileData.MimeType, ImageURL: p.FileData.FileURI})
			case p.FunctionCall != nil:
				callSeq++
				id := fmt.Sprintf("call_%s_%d", p.FunctionCall.Name, callSeq)
				pendingIDs[p.FunctionCall.Name] = append(pendingIDs[p.FunctionCall.Name], id)
				m.Content = append(m.Content, core.Content{Type: "tool_use", ToolCallID: id, ToolName: p.FunctionCall.Name, ToolInput: p.FunctionCall.Args})
			case p.FunctionResponse != nil:
				id := "call_" + p.FunctionResponse.Name
				if q := pendingIDs[p.FunctionResponse.Name]; len(q) > 0 {
					id, pendingIDs[p.FunctionResponse.Name] = q[0], q[1:]
				}
				m.Content = append(m.Content, core.Content{Type: "tool_result", ToolCallID: id, ToolName: p.FunctionResponse.Name, ToolResult: p.FunctionResponse.Response})
			}
		}
		r.Messages = append(r.Messages, m)
	}
	for _, t := range req.Tools {
		for _, fd := range t.FunctionDeclarations {
			r.Tools = append(r.Tools, core.Tool{Name: fd.Name, Description: fd.Description, InputSchema: fd.Parameters})
		}
	}
	r.ToolCount = len(r.Tools)
	r.EstTokens = Estimate(raw, r)
	deriveNeeds(r)
	return r, nil
}
