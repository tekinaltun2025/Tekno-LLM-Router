package codec

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// AddAnthropicCacheMarker adds a single ephemeral cache_control marker to the
// longest stable prefix (system, then tools, then the last user turn) when the
// caller did not provide one. It is only used for native Anthropic requests;
// DashScope and Gemini cache implicitly and reject foreign marker fields.
func AddAnthropicCacheMarker(raw []byte, minTokens int64, estimated int64) ([]byte, bool, error) {
	if minTokens > 0 && estimated < minTokens {
		return raw, false, nil
	}
	if bytes.Contains(raw, []byte("cache_control")) {
		return raw, false, nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return raw, false, err
	}
	marker := map[string]any{"type": "ephemeral"}
	if sys, ok := m["system"]; ok {
		switch s := sys.(type) {
		case string:
			if s != "" {
				m["system"] = []any{map[string]any{"type": "text", "text": s, "cache_control": marker}}
				out, err := json.Marshal(m)
				return out, err == nil, err
			}
		case []any:
			for i := len(s) - 1; i >= 0; i-- {
				if b, ok := s[i].(map[string]any); ok && b["type"] == "text" {
					b["cache_control"] = marker
					out, err := json.Marshal(m)
					return out, err == nil, err
				}
			}
		}
	}
	if tools, ok := m["tools"].([]any); ok && len(tools) > 0 {
		if b, ok := tools[len(tools)-1].(map[string]any); ok {
			b["cache_control"] = marker
			out, err := json.Marshal(m)
			return out, err == nil, err
		}
	}
	msgs, _ := m["messages"].([]any)
	for i := len(msgs) - 1; i >= 0; i-- {
		msg, ok := msgs[i].(map[string]any)
		if !ok {
			continue
		}
		switch c := msg["content"].(type) {
		case string:
			msg["content"] = []any{map[string]any{"type": "text", "text": c, "cache_control": marker}}
			out, err := json.Marshal(m)
			return out, err == nil, err
		case []any:
			for j := len(c) - 1; j >= 0; j-- {
				if b, ok := c[j].(map[string]any); ok && b["type"] == "text" {
					b["cache_control"] = marker
					out, err := json.Marshal(m)
					return out, err == nil, err
				}
			}
		}
	}
	return raw, false, fmt.Errorf("no cacheable text block found")
}
