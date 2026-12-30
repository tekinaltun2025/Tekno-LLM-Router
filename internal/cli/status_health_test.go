package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type overviewFake struct{ body string }

func (f overviewFake) RoundTrip(req *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	switch req.URL.Path {
	case "/admin/api/me":
		io.WriteString(w, `{"authenticated":true,"version":"4.6.1","language":"en"}`)
	case "/admin/api/overview":
		io.WriteString(w, f.body)
	default:
		w.WriteHeader(404)
	}
	return w.Result(), nil
}

func runStatus(t *testing.T, body string, args ...string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	const base = "http://router.invalid"
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	sc := &SessionCache{Path: filepath.Join(dir, sessionFileName), Now: func() time.Time { return now }}
	if err := sc.Save(base, cachedSession{Cookie: "c", CSRF: "x", ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	var o, e bytes.Buffer
	code := Run(append([]string{"--url", base, "--data", dir, "--config", filepath.Join(dir, "config.json")}, args...), Env{
		Stdout: &o, Stderr: &e, Getenv: func(string) string { return "" },
		HTTPClient: &http.Client{Transport: overviewFake{body}}, Now: func() time.Time { return now },
	})
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, e.String())
	}
	return o.String()
}

// status, sorunlu kayıtların yalnız en yeni 10'unu yeniden eskiye listeler; --json hepsini verir.
func TestStatusShowsLatestTenHealthProblems(t *testing.T) {
	base := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	rows := []map[string]any{}
	for i := 1; i <= 12; i++ {
		rows = append(rows, map[string]any{"model_id": fmt.Sprintf("p/m%02d", i), "consecutive_failures": 1,
			"last_error": "boom", "updated_at": base.Add(time.Duration(i) * time.Minute)})
	}
	// en yeni kayıt sağlıklı: listeye girmez, 10'luk yeri de harcamaz
	rows = append(rows, map[string]any{"model_id": "p/healthy", "consecutive_failures": 0, "updated_at": base.Add(time.Hour)})
	b, _ := json.Marshal(map[string]any{"health": rows})

	out := runStatus(t, string(b), "status")
	var got []string
	for _, l := range strings.Split(out, "\n") {
		if f := strings.Fields(l); len(f) > 0 && strings.HasPrefix(f[0], "p/") {
			got = append(got, f[0])
		}
	}
	want := "p/m12 p/m11 p/m10 p/m09 p/m08 p/m07 p/m06 p/m05 p/m04 p/m03"
	if strings.Join(got, " ") != want {
		t.Fatalf("got %v\n%s", got, out)
	}
	if !strings.Contains(out, "10/12") {
		t.Errorf("heading does not say the list is cut:\n%s", out)
	}

	full := runStatus(t, string(b), "status", "--json")
	if !strings.Contains(full, "p/m01") || !strings.Contains(full, "p/m02") {
		t.Errorf("--json must keep every row:\n%s", full)
	}
}
