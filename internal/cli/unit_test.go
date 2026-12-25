package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestI18nKeyParity(t *testing.T) {
	var onlyTR, onlyEN []string
	for k := range dictTR {
		if _, ok := dictEN[k]; !ok {
			onlyTR = append(onlyTR, k)
		}
	}
	for k := range dictEN {
		if _, ok := dictTR[k]; !ok {
			onlyEN = append(onlyEN, k)
		}
	}
	sort.Strings(onlyTR)
	sort.Strings(onlyEN)
	if len(onlyTR)+len(onlyEN) > 0 {
		t.Fatalf("dictionaries differ: only tr %v, only en %v", onlyTR, onlyEN)
	}
	// Aynı anahtarın iki dilde aynı sayıda biçim işareti (%d, %s, %q) olmalı.
	verb := regexp.MustCompile(`%[-+# 0-9.]*[a-zA-Z]`)
	for k, tr := range dictTR {
		if a, b := len(verb.FindAllString(tr, -1)), len(verb.FindAllString(dictEN[k], -1)); a != b {
			t.Errorf("key %s: %d verbs in tr, %d in en", k, a, b)
		}
		if strings.TrimSpace(tr) == "" || strings.TrimSpace(dictEN[k]) == "" {
			t.Errorf("key %s has an empty translation", k)
		}
	}
}

// Kaynakta T("anahtar") ile kullanılan her sabit anahtar sözlükte olmalı.
func TestI18nUsedKeysExist(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	re := regexp.MustCompile(`\.T\("([a-z0-9_]+)"[,)]`)
	used := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, _ := os.ReadFile(f)
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			used[m[1]] = true
		}
	}
	if len(used) < 50 {
		t.Fatalf("suspiciously few keys found: %d", len(used))
	}
	for k := range used {
		if _, ok := dictTR[k]; !ok {
			t.Errorf("key %q used but missing from the dictionaries", k)
		}
	}
	// Dinamik anahtarlar: help_<komut>, metric_<ad>
	for _, c := range []string{"status", "usage", "keys", "providers", "models", "routes", "requests", "settings",
		"sharing", "backup", "password", "login", "logout", "api", "tui", "help", "version", "quota"} {
		if _, ok := dictTR["help_"+c]; !ok {
			t.Errorf("missing help_%s", c)
		}
	}
	for _, m := range []string{"requests", "tokens", "errors"} {
		if _, ok := dictTR["metric_"+m]; !ok {
			t.Errorf("missing metric_%s", m)
		}
	}
}

func TestTurkishTextUsesTurkishLetters(t *testing.T) {
	// Sık yapılan ASCII'ye düşme hataları: bu sözcükler Türkçe sözlükte düzgün yazılmalı.
	bad := []string{"Calisma", "Yonetim", "Paylasim", "kapali", "acik", "Baglanti", "Gorev", "SAGLAYICI", "KIMLIK", "Guvenlik"}
	for k, v := range dictTR {
		for _, b := range bad {
			if strings.Contains(v, b) {
				t.Errorf("key %s contains ASCII-fied word %q: %s", k, b, v)
			}
		}
	}
	for _, want := range []string{"Çalışma süresi", "Yönetim", "Paylaşım", "KİMLİK", "SAĞLAYICI", "açık", "kapalı"} {
		found := false
		for _, v := range dictTR {
			if strings.Contains(v, want) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected Turkish text %q somewhere in the dictionary", want)
		}
	}
}

func TestTranslatorFallback(t *testing.T) {
	if got := NewTranslator("tr").T("state_on"); got != "açık" {
		t.Errorf("tr: %q", got)
	}
	if got := NewTranslator("en").T("state_on"); got != "on" {
		t.Errorf("en: %q", got)
	}
	if got := NewTranslator("de").Lang(); got != "en" {
		t.Errorf("unknown language should fall back to en, got %q", got)
	}
	if got := NewTranslator("en").T("no_such_key"); got != "no_such_key" {
		t.Errorf("missing key: %q", got)
	}
}

func TestParseArgs(t *testing.T) {
	cases := []struct {
		args []string
		cmd  string
		pos  []string
		want opts
		fl   map[string]string
	}{
		{[]string{"status"}, "status", nil, opts{}, map[string]string{}},
		{[]string{"-config", "c.json", "-data", "d", "keys", "add", "ev"}, "keys", []string{"add", "ev"}, opts{config: "c.json", data: "d"}, map[string]string{}},
		{[]string{"keys", "list", "--json", "--url", "http://h:1", "--lang=en", "-y"}, "keys", []string{"list"}, opts{json: true, url: "http://h:1", lang: "en", yes: true}, map[string]string{}},
		{[]string{"usage", "--days", "7", "--metric=tokens"}, "usage", nil, opts{}, map[string]string{"days": "7", "metric": "tokens"}},
		{[]string{"requests", "--errors", "--limit", "3"}, "requests", nil, opts{}, map[string]string{"errors": "true", "limit": "3"}},
		{[]string{"--data-dir", "x", "status"}, "status", nil, opts{data: "x"}, map[string]string{}},
		// api: komuttan SONRA --data istek gövdesidir; ÖNCE -data klasördür
		{[]string{"-data", "dd", "api", "POST", "/x", "--data", `{"a":1}`}, "api", []string{"POST", "/x"}, opts{data: "dd"}, map[string]string{"data": `{"a":1}`}},
		{[]string{"help", "keys"}, "help", []string{"keys"}, opts{}, map[string]string{}},
		{[]string{"keys", "-h"}, "keys", nil, opts{help: true}, map[string]string{}},
	}
	for _, c := range cases {
		p, err := parseArgs(c.args)
		if err != nil {
			t.Errorf("%v: %v", c.args, err)
			continue
		}
		if p.cmd != c.cmd || !reflect.DeepEqual(p.pos, c.pos) || p.o != c.want || !reflect.DeepEqual(p.fl, c.fl) {
			t.Errorf("%v: got cmd=%q pos=%q o=%+v fl=%v", c.args, p.cmd, p.pos, p.o, p.fl)
		}
	}
	for _, bad := range [][]string{{"status", "--nope"}, {"usage", "--days"}, {"status", "--json=maybe"}} {
		if _, err := parseArgs(bad); err == nil {
			t.Errorf("%v should be a usage error", bad)
		}
	}
}

func TestHasCommand(t *testing.T) {
	for _, a := range [][]string{nil, {}, {"--version"}, {"--reset-admin"}, {"-config", "x"}, {"-config=x", "-data", "y"}, {"-h"}} {
		if HasCommand(a) {
			t.Errorf("%v must start the server, not the CLI", a)
		}
	}
	for _, a := range [][]string{{"status"}, {"-config", "x", "keys"}, {"--json", "usage"}, {"-data", "d", "-config", "c", "help"}} {
		if !HasCommand(a) {
			t.Errorf("%v must run the CLI", a)
		}
	}
}

func TestReadLocalConfigNeverWrites(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "yok", "config.json")
	lc := readLocalConfig(missing)
	if lc.AdminPort == 0 || lc.AdminHost == "" {
		t.Fatalf("defaults missing: %+v", lc)
	}
	if _, err := os.Stat(filepath.Dir(missing)); err == nil {
		t.Fatal("reading a missing config must not create anything")
	}
	p := filepath.Join(dir, "config.json")
	// Eski biçimli (göç gerektiren) dosya: aynen kalmalı.
	body := `{"admin_host":"::1","admin_port":9999,"language":"en","providers":[{"id":"ollama"}],"unknown_field":1}`
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	lc = readLocalConfig(p)
	if lc.AdminHost != "::1" || lc.AdminPort != 9999 || lc.Language != "en" {
		t.Fatalf("parsed %+v", lc)
	}
	after, _ := os.ReadFile(p)
	if string(after) != body {
		t.Fatal("config file was modified")
	}
	if got := adminURL(lc.AdminHost, lc.AdminPort); got != "http://[::1]:9999" {
		t.Errorf("ipv6 url: %s", got)
	}
	if got := adminURL("0.0.0.0", 1); got != "http://127.0.0.1:1" {
		t.Errorf("wildcard host: %s", got)
	}
}

func TestSessionCache(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	sc := &SessionCache{Path: filepath.Join(dir, "sub", "cli-session.json"), Now: func() time.Time { return now }}
	if _, ok := sc.Load("http://a"); ok {
		t.Fatal("empty cache must miss")
	}
	if err := sc.Save("http://a", cachedSession{Cookie: "c1", CSRF: "x1", ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := sc.Save("http://b", cachedSession{Cookie: "c2", CSRF: "x2", ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(sc.Path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("cache mode %v", fi.Mode().Perm())
	}
	if c, ok := sc.Load("http://a"); !ok || c.Cookie != "c1" {
		t.Errorf("a: %+v %v", c, ok)
	}
	// süresi dolmuş kayıt yüklenmez
	now = now.Add(2 * time.Hour)
	if _, ok := sc.Load("http://a"); ok {
		t.Error("expired entry returned")
	}
	now = now.Add(-2 * time.Hour)
	if err := sc.Delete("http://a"); err != nil {
		t.Fatal(err)
	}
	if _, ok := sc.Load("http://a"); ok {
		t.Error("deleted entry returned")
	}
	if _, ok := sc.Load("http://b"); !ok {
		t.Error("other entry lost")
	}
	_ = sc.Delete("http://b")
	if _, err := os.Stat(sc.Path); err == nil {
		t.Error("empty cache file should be removed")
	}
	// bozuk dosya boş önbellek sayılır
	_ = os.MkdirAll(filepath.Dir(sc.Path), 0o700)
	_ = os.WriteFile(sc.Path, []byte("{not json"), 0o600)
	if _, ok := sc.Load("http://a"); ok {
		t.Error("corrupt cache must miss")
	}
}

func TestResolvePerson(t *testing.T) {
	r := &run{tr: NewTranslator("en")}
	people := []Person{{ID: "p_1", Name: "Ayşe"}, {ID: "p_2", Name: "Çiğdem"}, {ID: "p_3", Name: "dup"}, {ID: "p_4", Name: "DUP"}}
	if p, err := r.resolvePerson(people, "p_2"); err != nil || p.Name != "Çiğdem" {
		t.Errorf("by id: %v %v", p, err)
	}
	if p, err := r.resolvePerson(people, "ayşe"); err != nil || p.ID != "p_1" {
		t.Errorf("case-insensitive name: %v %v", p, err)
	}
	if _, err := r.resolvePerson(people, "yok"); err == nil {
		t.Error("unknown name must fail")
	}
	_, err := r.resolvePerson(people, "Dup")
	if err == nil || !strings.Contains(err.Error(), "p_3") || !strings.Contains(err.Error(), "p_4") {
		t.Errorf("ambiguous must list matches: %v", err)
	}
}
