package codec

import (
	"encoding/json"

	"github.com/tekinaltun/llm-router/internal/core"
)

// UsageFromResponse normalises the provider's usage object. Final cost is
// always computed from these numbers, never from an estimate.
func UsageFromResponse(format string, body []byte) (core.Usage, bool) {
	var u core.Usage
	var found bool
	switch format {
	case core.FormatAnthropic:
		var m struct {
			Usage *struct {
				InputTokens              int64 `json:"input_tokens"`
				OutputTokens             int64 `json:"output_tokens"`
				CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
				CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
			} `json:"usage"`
		}
		if json.Unmarshal(body, &m) == nil && m.Usage != nil {
			u.InputTokens = m.Usage.InputTokens
			u.OutputTokens = m.Usage.OutputTokens
			u.CacheWriteTokens = m.Usage.CacheCreationInputTokens
			u.CacheReadTokens = m.Usage.CacheReadInputTokens
			found = true
		}
	case core.FormatGemini:
		var m struct {
			UsageMetadata *struct {
				PromptTokenCount        int64 `json:"promptTokenCount"`
				CandidatesTokenCount    int64 `json:"candidatesTokenCount"`
				CachedContentTokenCount int64 `json:"cachedContentTokenCount"`
			} `json:"usageMetadata"`
		}
		if json.Unmarshal(body, &m) == nil && m.UsageMetadata != nil {
			cached := m.UsageMetadata.CachedContentTokenCount
			u.CacheReadTokens = cached
			u.InputTokens = m.UsageMetadata.PromptTokenCount - cached
			if u.InputTokens < 0 {
				u.InputTokens = 0
			}
			u.OutputTokens = m.UsageMetadata.CandidatesTokenCount
			found = true
		}
	case core.FormatResponses:
		var m struct {
			Usage *struct {
				InputTokens        int64 `json:"input_tokens"`
				OutputTokens       int64 `json:"output_tokens"`
				InputTokensDetails *struct {
					CachedTokens int64 `json:"cached_tokens"`
				} `json:"input_tokens_details"`
			} `json:"usage"`
		}
		if json.Unmarshal(body, &m) == nil && m.Usage != nil {
			cached := int64(0)
			if m.Usage.InputTokensDetails != nil {
				cached = m.Usage.InputTokensDetails.CachedTokens
			}
			u.CacheReadTokens = cached
			u.InputTokens = m.Usage.InputTokens - cached
			if u.InputTokens < 0 {
				u.InputTokens = 0
			}
			u.OutputTokens = m.Usage.OutputTokens
			found = true
		}
	default:
		var m struct {
			Usage *struct {
				PromptTokens        int64 `json:"prompt_tokens"`
				CompletionTokens    int64 `json:"completion_tokens"`
				PromptTokensDetails *struct {
					CachedTokens int64 `json:"cached_tokens"`
				} `json:"prompt_tokens_details"`
				CompletionTokensDetails *struct {
					ReasoningTokens int64 `json:"reasoning_tokens"`
				} `json:"completion_tokens_details"`
				InputTokens              int64 `json:"input_tokens"`
				OutputTokens             int64 `json:"output_tokens"`
				CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
				CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
			} `json:"usage"`
		}
		if json.Unmarshal(body, &m) == nil && m.Usage != nil {
			u.InputTokens = m.Usage.PromptTokens
			u.OutputTokens = m.Usage.CompletionTokens
			if m.Usage.InputTokens > 0 {
				u.InputTokens = m.Usage.InputTokens
			}
			if m.Usage.OutputTokens > 0 {
				u.OutputTokens = m.Usage.OutputTokens
			}
			if m.Usage.PromptTokensDetails != nil {
				cached := m.Usage.PromptTokensDetails.CachedTokens
				u.CacheReadTokens = cached
				u.InputTokens -= cached
				if u.InputTokens < 0 {
					u.InputTokens = 0
				}
			}
			if m.Usage.CacheReadInputTokens > 0 {
				u.CacheReadTokens = m.Usage.CacheReadInputTokens
			}
			if m.Usage.CacheCreationInputTokens > 0 {
				u.CacheWriteTokens = m.Usage.CacheCreationInputTokens
			}
			if m.Usage.CompletionTokensDetails != nil {
				u.ReasoningTokens = m.Usage.CompletionTokensDetails.ReasoningTokens
			}
			found = u.InputTokens > 0 || u.OutputTokens > 0 || u.CacheReadTokens > 0
		}
	}
	return u, found
}

// ResponseProvider extracts a router-reported upstream provider name, used by
// aggregators such as OpenRouter so the UI can show who actually answered.
func ResponseProvider(body []byte) string {
	var m struct {
		Provider   string `json:"provider"`
		XProvider  string `json:"x_provider"`
		ProviderID string `json:"provider_id"`
	}
	_ = json.Unmarshal(body, &m)
	if m.Provider != "" {
		return m.Provider
	}
	if m.XProvider != "" {
		return m.XProvider
	}
	return m.ProviderID
}

// IsRefusal reports whether a completed response is a provider refusal and
// therefore eligible for fallback before anything is sent to the client.
func IsRefusal(format string, body []byte) bool {
	switch format {
	case core.FormatAnthropic:
		var m struct {
			StopReason string `json:"stop_reason"`
		}
		_ = json.Unmarshal(body, &m)
		return m.StopReason == "refusal"
	case core.FormatGemini:
		var m struct {
			Candidates []struct {
				FinishReason string `json:"finishReason"`
			} `json:"candidates"`
		}
		_ = json.Unmarshal(body, &m)
		for _, c := range m.Candidates {
			if c.FinishReason == "SAFETY" || c.FinishReason == "PROHIBITED_CONTENT" {
				return true
			}
		}
		return false
	default:
		var m struct {
			Choices []struct {
				FinishReason string `json:"finish_reason"`
			} `json:"choices"`
			IncompleteDetails *struct {
				Reason string `json:"reason"`
			} `json:"incomplete_details"`
		}
		_ = json.Unmarshal(body, &m)
		for _, c := range m.Choices {
			if c.FinishReason == "content_filter" {
				return true
			}
		}
		return m.IncompleteDetails != nil && m.IncompleteDetails.Reason == "content_filter"
	}
}

// ResponseText extracts assistant text for optional content logs and token
// estimates. It never leaves the local machine.
func ResponseText(format string, body []byte) string {
	switch format {
	case core.FormatAnthropic:
		var m struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		}
		_ = json.Unmarshal(body, &m)
		var s string
		for _, c := range m.Content {
			if c.Type == "text" {
				s += c.Text
			}
		}
		return s
	case core.FormatGemini:
		var m struct {
			Candidates []struct {
				Content struct {
					Parts []struct {
						Text string `json:"text"`
					} `json:"parts"`
				} `json:"content"`
			} `json:"candidates"`
		}
		_ = json.Unmarshal(body, &m)
		var s string
		for _, c := range m.Candidates {
			for _, p := range c.Content.Parts {
				s += p.Text
			}
		}
		return s
	default:
		var m struct {
			Choices []struct {
				Message struct {
					Content any `json:"content"`
				} `json:"message"`
			} `json:"choices"`
			Output []struct {
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"output"`
		}
		_ = json.Unmarshal(body, &m)
		var s string
		for _, c := range m.Choices {
			if str, ok := c.Message.Content.(string); ok {
				s += str
			}
		}
		for _, o := range m.Output {
			for _, c := range o.Content {
				s += c.Text
			}
		}
		return s
	}
}
