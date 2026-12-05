package proxy

import (
	"encoding/json"
	"fmt"
	"net/http"
)

type errBody struct {
	Error struct {
		Message string `json:"message"`
		Type    string `json:"type"`
		Param   any    `json:"param,omitempty"`
		Code    string `json:"code,omitempty"`
	} `json:"error"`
}

func WriteError(w http.ResponseWriter, format string, status int, code, msg string, retryAfter int) {
	if retryAfter > 0 {
		w.Header().Set("Retry-After", fmt.Sprint(retryAfter))
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-LLM-Error-Code", code)
	w.WriteHeader(status)
	switch format {
	case "anthropic":
		typ := "api_error"
		switch status {
		case 400:
			typ = "invalid_request_error"
		case 401:
			typ = "authentication_error"
		case 403:
			typ = "permission_error"
		case 404:
			typ = "not_found_error"
		case 413:
			typ = "request_too_large"
		case 429:
			typ = "rate_limit_error"
		case 529:
			typ = "overloaded_error"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"type": "error", "error": map[string]any{"type": typ, "message": msg}})
	case "gemini":
		st := http.StatusText(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": status, "message": msg, "status": st}})
	default:
		var b errBody
		b.Error.Message = msg
		b.Error.Code = code
		switch status {
		case 400:
			b.Error.Type = "invalid_request_error"
		case 401:
			b.Error.Type = "authentication_error"
		case 403:
			b.Error.Type = "permission_error"
		case 404:
			b.Error.Type = "not_found_error"
		case 429:
			b.Error.Type = "rate_limit_error"
		default:
			b.Error.Type = "api_error"
		}
		_ = json.NewEncoder(w).Encode(b)
	}
}

func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
