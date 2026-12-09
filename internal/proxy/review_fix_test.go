package proxy

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClientErrorMasksUpstreamAuth(t *testing.T) {
	for _, code := range []int{401, 403} {
		st, msg := clientError(code, "Incorrect API key provided")
		if st != 502 || msg != "upstream provider rejected credentials" {
			t.Fatalf("%d -> %d %q", code, st, msg)
		}
	}
	if st, _ := clientError(429, "slow down"); st != 429 {
		t.Fatalf("429 değişmemeli: %d", st)
	}
}

func TestRedactSecrets(t *testing.T) {
	in := "Incorrect API key provided: sk-proj-abcdef123456 and Bearer abcdef12345678 AIzaSyA1234567890abcd"
	out := redactSecrets(in)
	for _, leak := range []string{"abcdef123456", "abcdef12345678", "AIzaSyA1234567890abcd"} {
		if strings.Contains(out, leak) {
			t.Fatalf("sızıntı %q: %s", leak, out)
		}
	}
	if redactSecrets("model not found") != "model not found" {
		t.Fatal("zararsız mesaj değişti")
	}
}

func TestIsErrorBody200(t *testing.T) {
	if !isErrorBody200([]byte(`{"error":{"message":"overloaded"}}`)) {
		t.Fatal("hata gövdesi yakalanmalı")
	}
	if isErrorBody200([]byte(`{"error":{"message":"x"},"usage":{"total_tokens":1}}`)) {
		t.Fatal("usage varsa hata sayılmaz")
	}
	if isErrorBody200([]byte(`{"choices":[{"message":{"content":"hi"}}]}`)) {
		t.Fatal("normal gövde")
	}
	if isErrorBody200([]byte(`not json`)) {
		t.Fatal("json değil")
	}
}

func TestExtractKeyGoogHeader(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/v1beta/models/x:generateContent?key=nope", nil)
	r.Header.Set("x-goog-api-key", " abc ")
	if k := extractKey(r); k != "abc" {
		t.Fatalf("key = %q", k)
	}
	r2 := httptest.NewRequest(http.MethodPost, "/v1beta/models/x:generateContent?key=nope", nil)
	if k := extractKey(r2); k != "" {
		t.Fatalf("query key kullanılmamalı: %q", k)
	}
}

func TestHeartbeatStopWaits(t *testing.T) {
	h := &heartbeatWriter{w: &strings.Builder{}, flush: func() {}}
	h.start()
	h.stop()
	h.stop() // ikinci çağrı güvenli
}
