package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tekinaltun/llm-router/internal/quota"
)

const quotaFixture = `{
 "claude": {"ok": false}, "manual": [{"id":"q_1","name":"elle"}], "usage": [],
 "auto": {"interval_minutes": 10, "last_run": "2026-12-25T09:00:00Z"},
 "providers": [
  {"id":"openrouter","name":"OpenRouter","billing":"credit","status":"ok","note":"","source":"api",
   "fetched_at":"2026-12-25T09:00:00Z",
   "states":{"free":"ok","subscription":"unknown","credit":"empty"},
   "windows":[
     {"key":"balance","scope":"credit","remaining":0,"limit":10,"used_percent":100,"unit":"usd"},
     {"key":"free_day","scope":"free","used":50,"limit":1000,"remaining":950,"unit":"requests","resets_at":"2026-12-26T00:00:00Z"}
   ],
   "free_models":27,"requests_day":12,"tokens_day":3400,"future_field":"kept"},
  {"id":"zai","name":"Z.ai","billing":"subscription","status":"ok","source":"api","fetched_at":"2026-12-25T09:00:00Z",
   "states":{"free":"unknown","subscription":"low","credit":"unknown"},
   "windows":[
     {"key":"five_hour","scope":"subscription","used_percent":93,"resets_at":"2026-12-25T12:00:00Z"},
     {"key":"mystery_window","scope":"all","used":4200,"unit":"tokens","info":true}
   ],
   "free_models":0,"requests_day":0,"tokens_day":0},
  {"id":"mistral","name":"Mistral","billing":"free","status":"unsupported","note":"sağlayıcı kalan kotayı bildirmiyor",
   "source":"measured","fetched_at":"","states":{"free":"unknown","subscription":"unknown","credit":"unknown"},
   "windows":null,"free_models":null,"requests_day":7,"tokens_day":1500}
 ]
}`

// quotaFake, yönetim API'sinin bellek içi sahtesidir (ağa çıkılmaz).
type quotaFake struct {
	body    string // GET /admin/api/quotas yanıtı
	putCode int    // PUT ayarının durum kodu (0 = 200)
	getCode int    // GET kota durum kodu (0 = 200)
	gets    []string
	puts    []string
	csrf    string
}

func (f *quotaFake) RoundTrip(req *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	switch {
	case req.URL.Path == "/admin/api/me":
		io.WriteString(w, `{"authenticated":true,"version":"4.6.0","language":"en"}`)
	case req.URL.Path == "/admin/api/quotas" && req.Method == "GET":
		f.gets = append(f.gets, req.URL.RawQuery)
		if f.getCode != 0 {
			w.WriteHeader(f.getCode)
		}
		io.WriteString(w, f.body)
	case req.URL.Path == "/admin/api/quotas/settings" && req.Method == "PUT":
		b, _ := io.ReadAll(req.Body)
		f.puts = append(f.puts, string(b))
		f.csrf = req.Header.Get(csrfHeader)
		if f.putCode != 0 {
			w.WriteHeader(f.putCode)
			io.WriteString(w, `{"error":"nope"}`)
		} else {
			io.WriteString(w, `{"ok":true}`)
		}
	default:
		w.WriteHeader(404)
	}
	return w.Result(), nil
}

func runQuota(t *testing.T, f *quotaFake, args ...string) (code int, out, errOut string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	const base = "http://router.invalid"
	now := time.Date(2026, 12, 25, 9, 5, 0, 0, time.UTC)
	sc := &SessionCache{Path: filepath.Join(dir, sessionFileName), Now: func() time.Time { return now }}
	if err := sc.Save(base, cachedSession{Cookie: "c", CSRF: "csrf-1", ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	var o, e bytes.Buffer
	code = Run(append([]string{"--url", base, "--data", dir, "--config", filepath.Join(dir, "config.json")}, args...), Env{
		Stdout: &o, Stderr: &e, Getenv: func(string) string { return "" },
		HTTPClient: &http.Client{Transport: f}, Now: func() time.Time { return now },
	})
	return code, o.String(), e.String()
}

func mustHave(t *testing.T, s string, subs ...string) {
	t.Helper()
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			t.Errorf("output does not contain %q:\n%s", sub, s)
		}
	}
}

func TestQuotaTable(t *testing.T) {
	f := &quotaFake{body: quotaFixture}
	code, out, errOut := runQuota(t, f, "quota")
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	t.Log("\n" + out)
	mustHave(t, out,
		"every 10 min",
		"OpenRouter", "free ok · credit empty", "27", "balance", "$0 / $10.00", "100%",
		"free / day", "950 / 1k req", " 50 ",
		"Z.ai", "subscription low", "5 hours", "93%", "mystery_window", "4.2k tok",
		"Mistral", "unsupported", "sağlayıcı kalan kotayı bildirmiyor", "today: 7 requests, 1.5k tokens",
	)
	if strings.Contains(out, "quota_") || strings.Contains(out, "col_") {
		t.Errorf("untranslated key in output:\n%s", out)
	}
	for _, l := range strings.Split(out, "\n") {
		if n := len([]rune(l)); n > 80 {
			t.Errorf("line is %d columns wide: %q", n, l)
		}
		// free_models null (Mistral) "-" kalır, 0 (Z.ai) "0" yazılır
		if strings.HasPrefix(l, "Mistral  ") && !strings.Contains(l, " - ") {
			t.Errorf("unknown free model count must be '-': %q", l)
		}
		if strings.HasPrefix(l, "Z.ai") && strings.Contains(l, "subscription low") && !strings.Contains(l, " 0 ") {
			t.Errorf("zero free models must be '0': %q", l)
		}
	}
	if len(f.gets) != 1 || f.gets[0] != "" {
		t.Errorf("plain call must not force a refresh: %q", f.gets)
	}
}

func TestQuotaTurkish(t *testing.T) {
	code, out, errOut := runQuota(t, &quotaFake{body: quotaFixture}, "quota", "--lang", "tr")
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	mustHave(t, out, "SAĞLAYICI", "ücretsiz uygun · kredi bitti", "abonelik az", "5 saat", "bakiye", "desteklenmiyor", "10 dakikada bir")
	for _, l := range strings.Split(out, "\n") {
		if n := len([]rune(l)); n > 80 {
			t.Errorf("line is %d columns wide: %q", n, l)
		}
	}
}

func TestQuotaRefresh(t *testing.T) {
	f := &quotaFake{body: quotaFixture}
	if code, _, errOut := runQuota(t, f, "quota", "--refresh"); code != ExitOK {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if len(f.gets) != 1 || f.gets[0] != "refresh=1" {
		t.Errorf("gets: %q", f.gets)
	}
}

func TestQuotaJSON(t *testing.T) {
	code, out, errOut := runQuota(t, &quotaFake{body: quotaFixture}, "quota", "--json")
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatal(err)
	}
	if len(m) != 2 || m["auto"] == nil || m["providers"] == nil {
		t.Errorf("only auto and providers expected: %s", out)
	}
	mustHave(t, out, "future_field", "interval_minutes")
}

func TestQuotaEmptyProviderList(t *testing.T) {
	for _, body := range []string{
		`{"auto":{"interval_minutes":0,"last_run":""},"providers":null}`,
		`{"auto":{"interval_minutes":0,"last_run":""},"providers":[]}`,
	} {
		code, out, errOut := runQuota(t, &quotaFake{body: body}, "quota")
		if code != ExitOK {
			t.Fatalf("exit %d: %s", code, errOut)
		}
		mustHave(t, out, "Automatic check: off", "No enabled providers")
	}
}

func TestQuotaOldServer(t *testing.T) {
	old := `{"claude":{"ok":false},"commandcode":{},"bailian":{},"manual":null,"usage":[]}`
	for _, args := range [][]string{{"quota"}, {"quota", "--json"}, {"quota", "--refresh"}} {
		code, out, errOut := runQuota(t, &quotaFake{body: old}, args...)
		if code != ExitError || out != "" {
			t.Errorf("%v: exit %d out %q", args, code, out)
		}
		mustHave(t, errOut, "does not report quotas")
	}
	_, _, errOut := runQuota(t, &quotaFake{body: old}, "quota", "--lang", "tr")
	mustHave(t, errOut, "Sunucu bu sürümde kota bildirmiyor")
	if code, _, errOut := runQuota(t, &quotaFake{getCode: 404, body: "404 page not found"}, "quota"); code != ExitError {
		t.Errorf("GET 404: exit %d", code)
	} else {
		mustHave(t, errOut, "does not report quotas")
	}
	for _, status := range []int{404, 405} {
		code, _, errOut := runQuota(t, &quotaFake{putCode: status}, "quota", "interval", "15")
		if code != ExitError {
			t.Errorf("status %d: exit %d", status, code)
		}
		mustHave(t, errOut, "does not report quotas")
	}
}

func TestQuotaInterval(t *testing.T) {
	for arg, want := range map[string]string{"15": "every 15 min", "0": "off", "1440": "every 1440 min"} {
		f := &quotaFake{}
		code, out, errOut := runQuota(t, f, "quota", "interval", arg)
		if code != ExitOK {
			t.Fatalf("%s: exit %d: %s", arg, code, errOut)
		}
		if len(f.puts) != 1 || f.puts[0] != `{"interval_minutes":`+arg+`}` || f.csrf != "csrf-1" {
			t.Errorf("%s: puts %q csrf %q", arg, f.puts, f.csrf)
		}
		mustHave(t, out, want)
	}
	for _, args := range [][]string{
		{"quota", "interval"}, {"quota", "interval", "4"}, {"quota", "interval", "1441"},
		{"quota", "interval", "abc"}, {"quota", "interval", "10", "x"}, {"quota", "nope"},
		{"quota", "interval", "--", "-5"},
	} {
		f := &quotaFake{body: quotaFixture}
		if code, _, _ := runQuota(t, f, args...); code != ExitUsage {
			t.Errorf("%v: exit %d, want usage", args, code)
		}
		if len(f.puts)+len(f.gets) != 0 {
			t.Errorf("%v reached the server", args)
		}
	}
}

func TestQuotaHelp(t *testing.T) {
	code, out, _ := runQuota(t, &quotaFake{}, "help", "quota", "--lang", "en")
	if code != ExitOK {
		t.Fatal(code)
	}
	mustHave(t, out, "quota interval <minutes|0>", "--refresh")
	for _, lang := range []string{"tr", "en"} {
		_, out, _ = runQuota(t, &quotaFake{}, "help", "--lang", lang)
		mustHave(t, out, "\n  quota ")
	}
}

const quotaRound2 = `{"auto":{"interval_minutes":10,"last_run":""},"providers":[
 {"id":"a","name":"Alfa","status":"ok","source":"api","states":{"credit":"empty"},"windows":[],"free_models":null},
 {"id":"b","name":"Beta","status":"ok","source":"api","states":{"free":"ok","subscription":"empty","credit":"empty"},"windows":[],"free_models":3},
 {"id":"c","name":"Gamma","status":"pending","source":"measured","states":{"free":"unknown"},"windows":[],"free_models":null},
 {"id":"d","name":"Delta","status":"ok","source":"api","states":{},"windows":[{"key":"balance","scope":"all","remaining":3.2,"unit":"cny"}],"free_models":null}
]}`

func TestQuotaRound2States(t *testing.T) {
	cases := []struct {
		lang       string
		rows       map[string]string
		movedToEnd string
	}{
		{"en", map[string]string{"Alfa": "credit empty", "Beta": "free ok · paid empty", "Gamma": "pending", "Delta": "-"}, "moved to the end"},
		{"tr", map[string]string{"Alfa": "kredi bitti", "Beta": "ücretsiz uygun · ücretli bitti", "Gamma": "sorgulanacak", "Delta": "-"}, "sona alındı"},
	}
	for _, c := range cases {
		code, out, errOut := runQuota(t, &quotaFake{body: quotaRound2}, "quota", "--lang", c.lang)
		if code != ExitOK {
			t.Fatalf("exit %d: %s", code, errOut)
		}
		mustHave(t, out, c.movedToEnd, "¥3.20")
		seen := 0
		for _, l := range strings.Split(out, "\n") {
			name, rest, _ := strings.Cut(l, "  ")
			want, ok := c.rows[name]
			if !ok || seen == len(c.rows) { // ilk tablo: sağlayıcı özeti
				continue
			}
			seen++
			// durum sütunu tam olarak beklenen metin: olmayan sınıf için "bilinmiyor" uydurulmaz
			if state, _, _ := strings.Cut(strings.TrimLeft(rest, " "), "  "); state != want {
				t.Errorf("%s %s: state %q, want %q", c.lang, name, state, want)
			}
		}
		if seen != len(c.rows) {
			t.Errorf("%s: %d provider rows:\n%s", c.lang, seen, out)
		}
	}
	// biten yoksa "sona alındı" satırı da yok
	_, out, _ := runQuota(t, &quotaFake{body: `{"auto":{"interval_minutes":10},"providers":[{"id":"c","name":"Gamma","status":"pending","states":{}}]}`}, "quota")
	if strings.Contains(out, "moved to the end") {
		t.Errorf("nothing is empty:\n%s", out)
	}
}

func TestQuotaNegativeAmounts(t *testing.T) {
	v := -0.42
	for unit, want := range map[string]string{"usd": "-$0.42", "cny": "-¥0.42"} {
		if _, _, left, _ := QuotaWindowCells(NewTranslator("en"), quota.Window{Key: "balance", Remaining: &v, Unit: unit}); left != want {
			t.Errorf("%s: %q, want %q", unit, left, want)
		}
	}
}
