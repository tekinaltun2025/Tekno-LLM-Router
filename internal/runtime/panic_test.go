package runtime

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tekinaltun/llm-router/internal/guard"
)

// Bir handler panic'lerse bağlantı sessizce kapanmamalı; 500 JSON dönmeli
// ve süreç ayakta kalmalı.
func TestPanicBecomes500(t *testing.T) {
	g, err := guard.NewGate([]string{"127.0.0.1:1", "127.0.0.1"}, nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	rt := &Runtime{running: map[string]*running{}}
	spec := listenerSpec{name: "t", addr: "127.0.0.1:0", gate: g,
		handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") })}
	if err := rt.startLocked(spec); err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	run := rt.running["t"]
	req := httptest.NewRequest("POST", "/admin/api/quick-share", strings.NewReader("{}"))
	req.Host = "127.0.0.1:1"
	rec := httptest.NewRecorder()
	run.srv.Handler.ServeHTTP(rec, req)
	if rec.Code != 500 {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "internal error") {
		t.Fatalf("body = %q", rec.Body.String())
	}
}
