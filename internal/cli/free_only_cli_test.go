package cli

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type editFake struct{ puts map[string]string }

func (f editFake) RoundTrip(req *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	if req.Method == "PUT" {
		b, _ := io.ReadAll(req.Body)
		f.puts[req.URL.Path] = string(b)
		io.WriteString(w, `{"ok":true}`)
		return w.Result(), nil
	}
	switch req.URL.Path {
	case "/admin/api/me":
		io.WriteString(w, `{"authenticated":true,"version":"4.7.0","language":"en"}`)
	case "/admin/api/routing":
		io.WriteString(w, `{"routing":{"routes":[{"name":"Deneme","models":["p/a"],"mode":"fallback","free_only":true,"prompt":"x"},{"name":"Other","models":[]}]}}`)
	case "/admin/api/providers":
		io.WriteString(w, `{"providers":[{"provider":{"id":"kilo","name":"Kilo","enabled":true,"billing":"credit"}}]}`)
	case "/admin/api/models":
		io.WriteString(w, `{"models":[]}`)
	default:
		w.WriteHeader(404)
	}
	return w.Result(), nil
}

func runEdit(t *testing.T, args ...string) (string, map[string]string, int) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	const base = "http://router.invalid"
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	sc := &SessionCache{Path: filepath.Join(dir, sessionFileName), Now: func() time.Time { return now }}
	if err := sc.Save(base, cachedSession{Cookie: "c", CSRF: "x", ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	f := editFake{puts: map[string]string{}}
	var o, e bytes.Buffer
	code := Run(append([]string{"--url", base, "--data", dir, "--config", filepath.Join(dir, "config.json"), "--lang", "en"}, args...), Env{
		Stdout: &o, Stderr: &e, Getenv: func(string) string { return "" },
		HTTPClient: &http.Client{Transport: f}, Now: func() time.Time { return now },
	})
	return o.String() + e.String(), f.puts, code
}

func TestRoutesFreeOnly(t *testing.T) {
	out, puts, code := runEdit(t, "routes", "free-only", "Other", "on")
	if code != ExitOK || !strings.Contains(puts["/admin/api/routing"], `{"free_only":true,"models":[],"name":"Other"}`) {
		t.Fatalf("exit %d: %s %s", code, out, puts)
	}
	// kapatmak alanı siler; başka bir düzenleme işareti korur
	if _, puts, _ = runEdit(t, "routes", "free-only", "Deneme", "off"); strings.Contains(puts["/admin/api/routing"], "free_only") {
		t.Fatalf("off: %s", puts)
	}
	if _, puts, _ = runEdit(t, "routes", "mode", "Deneme", "balanced"); !strings.Contains(puts["/admin/api/routing"], `"free_only":true`) {
		t.Fatalf("mode: %s", puts)
	}
	if out, _, _ = runEdit(t, "routes", "show", "Deneme"); !strings.Contains(out, "Free only: on") {
		t.Fatalf("show: %s", out)
	}
	if out, _, _ = runEdit(t, "routes"); !strings.Contains(out, "fallback, free only") {
		t.Fatalf("list: %s", out)
	}
	if _, puts, code = runEdit(t, "routes", "free-only", "Other", "belki"); code == ExitOK || len(puts) != 0 {
		t.Fatalf("geçersiz değer: %d %s", code, puts)
	}
}

func TestProvidersAutoAdd(t *testing.T) {
	out, puts, code := runEdit(t, "providers", "auto-add", "kilo", "off")
	body := puts["/admin/api/providers"]
	if code != ExitOK || !strings.Contains(body, `"no_auto_add":true`) || !strings.Contains(body, `"billing":"credit"`) {
		t.Fatalf("exit %d: %s %s", code, out, body)
	}
	if _, puts, _ = runEdit(t, "providers", "auto-add", "kilo", "on"); strings.Contains(puts["/admin/api/providers"], `"no_auto_add":true`) {
		t.Fatalf("on: %s", puts)
	}
	if _, puts, code = runEdit(t, "providers", "auto-add", "kilo"); code == ExitOK || len(puts) != 0 {
		t.Fatalf("eksik değer: %d %s", code, puts)
	}
}
