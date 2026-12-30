package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tekinaltun/llm-router/internal/admin"
	"github.com/tekinaltun/llm-router/internal/cli"
	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
	"github.com/tekinaltun/llm-router/internal/guard"
	"github.com/tekinaltun/llm-router/internal/secure"
)

// cliFix, gerçek yönetim işleyicisi önünde CLI'yi sürmek için düzenektir.
// DİKKAT: her kurulum PATH'i boşaltır; böylece `secret-tool` bulunamaz ve
// sağlayıcı anahtarı işlemleri OS anahtarlığına (canlı yönlendiricinin anahtarlarına)
// değil şifreli yerel kasaya gider.
type cliFix struct {
	t        *testing.T
	h        *harness
	ts       *httptest.Server
	cfgPath  string
	dataDir  string
	password string
	env      map[string]string

	mu     sync.Mutex
	logins int
	hits   map[string]int
	hook   func(w http.ResponseWriter, r *http.Request, body []byte) bool
}

func newCLIFix(t *testing.T, initToken bool) *cliFix { return newCLIFixPW(t, initToken, true) }

// newCLIFixPW, setPassword=false ile taze kurulumu (yönetim parolası henüz yok) taklit eder.
func newCLIFixPW(t *testing.T, initToken, setPassword bool) *cliFix {
	t.Helper()
	t.Setenv("PATH", t.TempDir()) // keyring güvenliği: secret-tool bulunamaz
	h := newHarness(t, opts{})
	f := &cliFix{t: t, h: h, password: "correct-horse-battery", dataDir: h.app.DataDir,
		env: map[string]string{}, hits: map[string]int{}}
	if setPassword {
		hash, err := secure.HashPassword(f.password)
		if err != nil {
			t.Fatal(err)
		}
		if err := h.st.SetAdminHash(hash); err != nil {
			t.Fatal(err)
		}
	}
	if initToken {
		if err := h.app.InitLocalToken(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(h.app.RemoveLocalToken)
	}
	gate, err := guard.NewGate([]string{"127.0.0.1", "localhost"}, []string{"http://127.0.0.1"}, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	srv := admin.New(h.app, gate)
	t.Cleanup(srv.Close)
	inner := srv.Handler()
	f.ts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		f.mu.Lock()
		f.hits[r.Method+" "+r.URL.Path]++
		if r.Method == "POST" && r.URL.Path == "/admin/api/login" {
			f.logins++
		}
		hook := f.hook
		f.mu.Unlock()
		if hook != nil && hook(w, r, body) {
			return
		}
		inner.ServeHTTP(w, r)
	}))
	t.Cleanup(f.ts.Close)
	port := f.ts.Listener.Addr().(interface{ String() string }).String()
	port = port[strings.LastIndex(port, ":")+1:]
	f.cfgPath = filepath.Join(t.TempDir(), "config.json")
	cfg := fmt.Sprintf(`{"admin_host":"127.0.0.1","admin_port":%s,"language":"en"}`, port)
	if err := os.WriteFile(f.cfgPath, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *cliFix) loginCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.logins
}

func (f *cliFix) hitCount(key string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hits[key]
}

// runWith, CLI'yi verilen ortamla çalıştırır; çıkış kodu, stdout ve stderr döner.
func (f *cliFix) runWith(mod func(*cli.Env), args ...string) (int, string, string) {
	f.t.Helper()
	var out, errb bytes.Buffer
	env := cli.Env{
		Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb,
		Getenv:  func(k string) string { return f.env[k] },
		Version: "test",
		Now:     time.Now,
	}
	if mod != nil {
		mod(&env)
	}
	full := append([]string{"-config", f.cfgPath, "-data", f.dataDir, "--lang", "en"}, args...)
	code := cli.Run(full, env)
	return code, out.String(), errb.String()
}

func (f *cliFix) run(args ...string) (int, string, string) { return f.runWith(nil, args...) }

// ok, komutun 0 çıkış koduyla bittiğini doğrular ve stdout'u verir.
func (f *cliFix) ok(args ...string) string {
	f.t.Helper()
	code, out, errb := f.run(args...)
	if code != 0 {
		f.t.Fatalf("%v: exit %d\nstdout: %s\nstderr: %s", args, code, out, errb)
	}
	return out
}

func (f *cliFix) expectCode(want int, args ...string) (string, string) {
	f.t.Helper()
	code, out, errb := f.run(args...)
	if code != want {
		f.t.Fatalf("%v: exit %d, want %d\nstdout: %s\nstderr: %s", args, code, want, out, errb)
	}
	return out, errb
}

func (f *cliFix) json(args ...string) map[string]any {
	f.t.Helper()
	out := f.ok(append(args, "--json")...)
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		f.t.Fatalf("%v --json: not a JSON object: %v\n%s", args, err, out)
	}
	return m
}

func (f *cliFix) cachedCookie() string {
	b, err := os.ReadFile(filepath.Join(f.dataDir, "cli-session.json"))
	if err != nil {
		f.t.Fatal(err)
	}
	var m map[string]struct {
		Cookie string `json:"cookie"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		f.t.Fatal(err)
	}
	for _, v := range m {
		return v.Cookie
	}
	f.t.Fatal("no cached session")
	return ""
}

func contains(t *testing.T, s string, subs ...string) {
	t.Helper()
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			t.Errorf("output lacks %q:\n%s", sub, s)
		}
	}
}

// ---- sunucu: yerel jetonla giriş --------------------------------------------------

func rawLogin(t *testing.T, url string, body string) (int, map[string]any, []*http.Cookie) {
	t.Helper()
	resp, err := http.Post(url+"/admin/api/login", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var m map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&m)
	return resp.StatusCode, m, resp.Cookies()
}

func TestLocalTokenLoginServer(t *testing.T) {
	f := newCLIFix(t, true)
	tokBytes, err := os.ReadFile(filepath.Join(f.dataDir, "cli.token"))
	if err != nil {
		t.Fatal(err)
	}
	tok := strings.TrimSpace(string(tokBytes))
	if tok == "" || !strings.HasSuffix(string(tokBytes), "\n") {
		t.Fatalf("token file content %q", tokBytes)
	}

	// doğru jeton: normal oturum (çerez + csrf)
	code, m, cookies := rawLogin(t, f.ts.URL, `{"local_token":"`+tok+`"}`)
	if code != 200 || m["csrf"] == "" || m["csrf"] == nil || len(cookies) == 0 {
		t.Fatalf("token login: %d %v", code, m)
	}
	req, _ := http.NewRequest("GET", f.ts.URL+"/admin/api/me", nil)
	req.AddCookie(cookies[0])
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("session from token login does not work: %v %v", resp, err)
	}
	resp.Body.Close()
	audit, _ := f.h.st.ListAudit(5)
	found := false
	for _, a := range audit {
		if a.Action == "login_success" && strings.Contains(a.Detail, "method=local_token") {
			found = true
		}
	}
	if !found {
		t.Fatalf("audit lacks local_token login: %+v", audit)
	}

	// yanlış jeton: 401, sınırlayıcı sayılmaz; ardından doğru parola girişi hâlâ çalışır
	for i := 0; i < 40; i++ {
		c, m, _ := rawLogin(t, f.ts.URL, `{"local_token":"yanlis-`+fmt.Sprint(i)+`"}`)
		if c != 401 || m["error"] != "invalid local token" {
			t.Fatalf("wrong token #%d: %d %v", i, c, m)
		}
	}
	if banned, _ := f.h.app.Limiter.Banned("admin:127.0.0.1"); banned {
		t.Fatal("wrong local tokens must not feed the limiter")
	}
	if c, m, _ := rawLogin(t, f.ts.URL, `{"password":"`+f.password+`"}`); c != 200 {
		t.Fatalf("password login after wrong tokens: %d %v", c, m)
	}
	audit, _ = f.h.st.ListAudit(60)
	failures := 0
	for _, a := range audit {
		if a.Action == "login_failure" && strings.Contains(a.Detail, "method=local_token") {
			failures++
		}
	}
	if failures == 0 {
		t.Error("wrong tokens must be audited as login_failure with the method")
	}

	// gövdede ikisi de yok: 400; yanlış parola: 401 (davranış değişmedi)
	if c, _, _ := rawLogin(t, f.ts.URL, `{}`); c != 400 {
		t.Errorf("empty body: %d", c)
	}
	if c, _, _ := rawLogin(t, f.ts.URL, `{"password":"yanlis"}`); c != 401 {
		t.Errorf("wrong password: %d", c)
	}
}

func TestLocalTokenNotInitialisedAndLifecycle(t *testing.T) {
	f := newCLIFix(t, false)
	if f.h.app.CheckLocalToken("") || f.h.app.CheckLocalToken("x") {
		t.Fatal("uninitialised token must never validate")
	}
	if c, m, _ := rawLogin(t, f.ts.URL, `{"local_token":"x"}`); c != 401 {
		t.Fatalf("token login without init: %d %v", c, m)
	}
	if c, _, _ := rawLogin(t, f.ts.URL, `{"password":"`+f.password+`"}`); c != 200 {
		t.Fatalf("password login: %d", c)
	}

	if err := f.h.app.InitLocalToken(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(f.dataDir, "cli.token")
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("token file mode %v", fi.Mode().Perm())
	}
	b, _ := os.ReadFile(path)
	tok := strings.TrimSpace(string(b))
	if !f.h.app.CheckLocalToken(tok) || f.h.app.CheckLocalToken(tok+"x") || f.h.app.CheckLocalToken("") {
		t.Fatal("CheckLocalToken wrong")
	}
	// yeniden başlatma yeni jeton üretir (eskisi geçersiz)
	if err := f.h.app.InitLocalToken(); err != nil {
		t.Fatal(err)
	}
	if f.h.app.CheckLocalToken(tok) {
		t.Fatal("old token still valid after re-init")
	}
	f.h.app.RemoveLocalToken()
	if _, err := os.Stat(path); err == nil {
		t.Fatal("token file not removed")
	}
	if f.h.app.CheckLocalToken(tok) {
		t.Fatal("token valid after removal")
	}
	// geçici dosya artığı kalmamalı
	entries, _ := os.ReadDir(f.dataDir)
	for _, e := range entries {
		if strings.Contains(e.Name(), "cli.token") {
			t.Errorf("leftover %s", e.Name())
		}
	}
}

// ---- istemci: giriş sırası, önbellek, 401, ulaşılamayan sunucu ------------------------

func TestCLILoginOrderTokenThenPassword(t *testing.T) {
	f := newCLIFix(t, true)
	// 1) jeton dosyası: parola gerekmeden oturum
	m := f.json("login")
	if m["method"] != "token" {
		t.Fatalf("expected token login, got %v", m)
	}

	// 2) eskimiş jeton dosyası + ortam parolası → parolaya düşer
	os.Remove(filepath.Join(f.dataDir, "cli-session.json"))
	if err := os.WriteFile(filepath.Join(f.dataDir, "cli.token"), []byte("eski-jeton\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.env["LLM_ROUTER_ADMIN_PASSWORD"] = f.password
	if m := f.json("login"); m["method"] != "env" {
		t.Fatalf("expected env fallback, got %v", m)
	}

	// 3) eski sunucu: jetonlu girişe 400 döner → yine parolaya düşer
	os.Remove(filepath.Join(f.dataDir, "cli-session.json"))
	b, _ := os.ReadFile(filepath.Join(f.dataDir, "cli.token"))
	_ = b
	f.mu.Lock()
	f.hook = func(w http.ResponseWriter, r *http.Request, body []byte) bool {
		if r.URL.Path == "/admin/api/login" && bytes.Contains(body, []byte("local_token")) {
			http.Error(w, `{"error":"password required"}`, 400)
			return true
		}
		return false
	}
	f.mu.Unlock()
	if m := f.json("login"); m["method"] != "env" {
		t.Fatalf("old-server fallback: %v", m)
	}
	f.mu.Lock()
	f.hook = nil
	f.mu.Unlock()

	// 4) terminal parola istemi (ortam parolası yok, jeton eskimiş)
	os.Remove(filepath.Join(f.dataDir, "cli-session.json"))
	delete(f.env, "LLM_ROUTER_ADMIN_PASSWORD")
	asked := 0
	code, out, errb := f.runWith(func(e *cli.Env) {
		e.StdinIsTerminal = true
		e.ReadPassword = func() (string, error) { asked++; return f.password, nil }
	}, "login")
	if code != 0 || asked != 1 || !strings.Contains(out, "prompt") {
		t.Fatalf("prompt login: %d asked=%d\n%s\n%s", code, asked, out, errb)
	}

	// 5) hiçbiri yok ve terminal yok → çıkış kodu 4
	os.Remove(filepath.Join(f.dataDir, "cli-session.json"))
	_, errb2 := f.expectCode(4, "status")
	contains(t, errb2, "Login failed")

	// 6) yanlış parola → çıkış kodu 4; parola komut çıktısında yok
	f.env["LLM_ROUTER_ADMIN_PASSWORD"] = "yanlis-parola-123"
	_, errb3 := f.expectCode(4, "status")
	if strings.Contains(errb3, "yanlis-parola-123") {
		t.Error("password leaked into stderr")
	}
}

func TestCLIWithURLIgnoresTokenFile(t *testing.T) {
	f := newCLIFix(t, true)
	// --url verilince jeton dosyası kullanılmaz: parola yoksa giriş başarısız olmalı
	f.expectCode(4, "--url", f.ts.URL, "status")
	f.env["LLM_ROUTER_ADMIN_PASSWORD"] = f.password
	f.ok("--url", f.ts.URL, "status")
}

func TestCLISessionCacheReuseAnd401Retry(t *testing.T) {
	f := newCLIFix(t, true)
	f.ok("status")
	if f.loginCount() != 1 {
		t.Fatalf("logins after first command: %d", f.loginCount())
	}
	fi, err := os.Stat(filepath.Join(f.dataDir, "cli-session.json"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("session cache: %v %v", fi, err)
	}
	f.ok("keys", "list")
	f.ok("status")
	if f.loginCount() != 1 {
		t.Fatalf("cached session was not reused: %d logins", f.loginCount())
	}

	// sunucu oturumu düşürür → 401 → bir kez yeniden giriş → istek tekrarlanır
	f.h.st.DeleteAdminSession(secure.HashToken(f.cachedCookie()))
	out := f.ok("keys", "list")
	contains(t, out, "Master API")
	if f.loginCount() != 2 {
		t.Fatalf("expected exactly one re-login, logins=%d", f.loginCount())
	}

	// sürekli 401 veren uç: bir yeniden giriş + bir tekrar, sonra hata (döngü yok)
	f.mu.Lock()
	f.hook = func(w http.ResponseWriter, r *http.Request, body []byte) bool {
		if r.URL.Path == "/admin/api/people" {
			http.Error(w, `{"error":"session expired"}`, 401)
			return true
		}
		return false
	}
	f.hits = map[string]int{}
	f.mu.Unlock()
	before := f.loginCount()
	_, errb := f.expectCode(1, "keys", "list")
	contains(t, errb, "session expired")
	if got := f.loginCount() - before; got != 1 {
		t.Errorf("re-logins on persistent 401: %d, want 1", got)
	}
	if got := f.hitCount("GET /admin/api/people"); got != 2 {
		t.Errorf("request attempts on persistent 401: %d, want 2", got)
	}
}

func TestCLIServerUnreachable(t *testing.T) {
	f := newCLIFix(t, true)
	dead := httptest.NewServer(http.NotFoundHandler())
	url := dead.URL
	dead.Close()
	f.env["LLM_ROUTER_ADMIN_PASSWORD"] = f.password
	_, errb := f.expectCode(3, "--url", url, "status")
	contains(t, errb, "not running at "+url, "llm-router")
	// kimlik bilgisi olmasa da ulaşılamazlık (3) giriş hatasından (4) önce bildirilir
	delete(f.env, "LLM_ROUTER_ADMIN_PASSWORD")
	f.expectCode(3, "--url", url, "keys")
	// yapılandırma dosyasından türetilen adres (sunucu kapalı)
	f.ts.Close()
	f.expectCode(3, "status")
}

func TestCLIGlobalFlagsBeforeAndAfterCommand(t *testing.T) {
	f := newCLIFix(t, true)
	var out1, out2, err1 bytes.Buffer
	env := cli.Env{Stdin: strings.NewReader(""), Stdout: &out1, Stderr: &err1, Getenv: func(string) string { return "" }, Version: "t"}
	if c := cli.Run([]string{"-config", f.cfgPath, "-data", f.dataDir, "--lang", "en", "status"}, env); c != 0 {
		t.Fatalf("flags before: %d %s", c, err1.String())
	}
	env.Stdout = &out2
	if c := cli.Run([]string{"status", "--lang", "en", "-data", f.dataDir, "-config", f.cfgPath}, env); c != 0 {
		t.Fatalf("flags after: %d %s", c, err1.String())
	}
	contains(t, out1.String(), "Uptime")
	contains(t, out2.String(), "Uptime")
}

func TestCLILanguageFollowsServer(t *testing.T) {
	f := newCLIFix(t, true)
	if err := f.h.app.SetLanguage("tr"); err != nil {
		t.Fatal(err)
	}
	// --lang vermeden, yapılandırma dosyası "en" dese bile sunucu dili (tr) kazanır
	var out bytes.Buffer
	code := cli.Run([]string{"-config", f.cfgPath, "-data", f.dataDir, "status"},
		cli.Env{Stdout: &out, Stderr: io.Discard, Getenv: func(string) string { return "" }, Version: "t"})
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	contains(t, out.String(), "Çalışma süresi", "Yönetim", "Paylaşım")
	out.Reset()
	code = cli.Run([]string{"-config", f.cfgPath, "-data", f.dataDir, "--lang", "en", "status"},
		cli.Env{Stdout: &out, Stderr: io.Discard, Getenv: func(string) string { return "" }, Version: "t"})
	contains(t, out.String(), "Uptime")
}

// ---- komutlar ---------------------------------------------------------------------

func (f *cliFix) seedRequests(n int) {
	f.t.Helper()
	for i := 0; i < n; i++ {
		resp, body := f.h.post(f.t, "/v1/chat/completions", openAIBody("auto", false), nil)
		if resp.StatusCode != 200 {
			f.t.Fatalf("seed request: %d %s", resp.StatusCode, body)
		}
	}
}

func TestCLIStatusAndUsage(t *testing.T) {
	f := newCLIFix(t, true)
	f.seedRequests(3)
	out := f.ok("status")
	contains(t, out, "Tekno LLM Router", "Uptime", "Admin", "Sharing", "Today", "3 requests", "No health problems")
	m := f.json("status")
	if today := m["today"].(map[string]any); today["requests"].(float64) != 3 {
		t.Fatalf("status --json today: %v", today)
	}
	out = f.ok("usage", "--days", "7")
	contains(t, out, "Daily requests (last 7 days)", "Monthly requests", "Top models", "Top providers", "Top keys")
	contains(t, f.ok("usage", "--metric", "tokens"), "Daily tokens")
	contains(t, f.ok("usage", "--metric", "errors"), "Daily errors")
	f.expectCode(2, "usage", "--days", "31")
	f.expectCode(2, "usage", "--days", "0")
	f.expectCode(2, "usage", "--metric", "bogus")
	if m := f.json("usage"); m["daily_series"] == nil {
		t.Fatalf("usage --json: %v", m)
	}
}

func TestCLIKeys(t *testing.T) {
	f := newCLIFix(t, true)
	out := f.ok("keys", "add", "Çiğdem", "Evi")
	contains(t, out, "Key created: Çiğdem Evi", "llmr_")
	m := f.json("keys", "add", "ayse")
	key := m["api_key"].(string)
	if !strings.HasPrefix(key, "llmr_") {
		t.Fatalf("api_key: %v", m)
	}
	list := f.ok("keys", "list")
	contains(t, list, "Çiğdem Evi", "ayse", "active", "Master API", "NAME")
	if strings.Contains(list, key) {
		t.Error("list must not print full keys")
	}
	// ad (büyük/küçük harf duyarsız) ile duraklat / sürdür
	contains(t, f.ok("keys", "pause", "AYSE"), "Key paused: ayse")
	contains(t, f.ok("keys", "list"), "paused")
	contains(t, f.ok("keys", "resume", "ayse"), "Key resumed")
	// show tam anahtarı verir
	if shown := strings.TrimSpace(f.ok("keys", "show", "ayse")); shown != key {
		t.Fatalf("keys show printed %q", shown)
	}
	// reset: terminal yok → --yes şart
	f.expectCode(2, "keys", "reset", "ayse")
	out = f.ok("keys", "reset", "ayse", "--yes")
	newKey := ""
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "llmr_") {
			newKey = l
		}
	}
	if newKey == "" || newKey == key {
		t.Fatalf("reset must print a new key: %q", out)
	}
	// silme: onay şart; --yes ile silinir
	f.expectCode(2, "keys", "delete", "ayse")
	contains(t, f.ok("keys", "list"), "ayse")
	contains(t, f.ok("keys", "delete", "ayse", "--yes"), "Key deleted")
	if strings.Contains(f.ok("keys", "list"), "ayse") {
		t.Error("deleted key still listed")
	}
	// bilinmeyen / belirsiz ad
	_, errb := f.expectCode(1, "keys", "pause", "yok-boyle-biri")
	contains(t, errb, "no such key")
	f.ok("keys", "add", "ikiz")
	f.ok("keys", "add", "IKIZ")
	_, errb = f.expectCode(1, "keys", "pause", "ikiz")
	contains(t, errb, "more than one key", "p_")
	// master: gösterilir; duraklatılamaz/silinemez (sunucu 409 metni)
	mk := f.json("keys", "master")
	if !strings.HasPrefix(mk["api_key"].(string), "llmr_") {
		t.Fatalf("master: %v", mk)
	}
	_, errb = f.expectCode(1, "keys", "pause", "master")
	contains(t, errb, "cannot be paused")
	_, errb = f.expectCode(1, "keys", "delete", "master", "--yes")
	contains(t, errb, "cannot be deleted")
	f.expectCode(2, "keys", "master", "--reset")
	mk2 := f.json("keys", "master", "--reset", "--yes")
	if mk2["api_key"] == mk["api_key"] {
		t.Error("master reset must change the key")
	}
	f.expectCode(2, "keys", "add")
	f.expectCode(2, "keys", "nope")
}

func TestCLIConfirmPromptOnTerminal(t *testing.T) {
	f := newCLIFix(t, true)
	f.ok("keys", "add", "silinecek")
	term := func(in string) func(*cli.Env) {
		return func(e *cli.Env) { e.StdinIsTerminal = true; e.Stdin = strings.NewReader(in) }
	}
	code, _, errb := f.runWith(term("n\n"), "keys", "delete", "silinecek")
	if code != 1 || !strings.Contains(errb, "cancelled") {
		t.Fatalf("answer n: %d %s", code, errb)
	}
	code, _, errb = f.runWith(term("\n"), "keys", "delete", "silinecek")
	if code != 1 {
		t.Fatalf("default answer must be No: %d %s", code, errb)
	}
	code, out, errb := f.runWith(term("y\n"), "keys", "delete", "silinecek")
	if code != 0 || !strings.Contains(out, "Key deleted") || !strings.Contains(errb, "[y/N]") {
		t.Fatalf("answer y: %d %s %s", code, out, errb)
	}
}

func TestCLIProviders(t *testing.T) {
	f := newCLIFix(t, true)
	list := f.ok("providers")
	contains(t, list, "fake-openai", "Fake OpenAI", "ID", "env:FAKE_OPENAI_KEY", "2/2")

	contains(t, f.ok("providers", "disable", "fake-openai"), "Provider disabled")
	if !strings.Contains(f.ok("providers", "list"), "off") {
		t.Error("disabled state not shown")
	}
	contains(t, f.ok("providers", "enable", "fake-openai"), "Provider enabled")
	if p, _ := f.h.app.Config().Provider("fake-openai"); !p.Enabled {
		t.Fatal("provider not re-enabled in the server config")
	}
	// bilinmeyen sağlayıcı
	_, errb := f.expectCode(1, "providers", "enable", "yok")
	contains(t, errb, "provider not found")

	// bağlantı sınaması
	contains(t, f.ok("providers", "test", "fake-openai"), "connection ok")
	// keşif
	contains(t, f.ok("providers", "discover", "fake-openai"), "models found")

	// başarısız sınama: sağlayıcının hata metni gösterilir, çıkış kodu 1
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		_, _ = w.Write([]byte(`{"error":{"message":"bad key from upstream"}}`))
	}))
	defer bad.Close()
	if err := f.h.app.Update(func(c *config.Config) error {
		c.Providers = append(c.Providers, config.Provider{ID: "bad", Name: "Bad", Kind: "custom",
			BaseURL: bad.URL + "/v1", OpenAIBaseURL: bad.URL + "/v1", AuthStyle: "none", Enabled: false,
			AllowPrivate: true, SourceURL: "https://example.invalid", VerifiedAt: config.VerifiedAt})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	out, errb0 := f.expectCode(1, "providers", "test", "bad")
	contains(t, errb0, "connection test failed", "401")
	if n := strings.Count(out+errb0, "connection test failed"); n != 1 {
		t.Errorf("failure printed %d times, want once:\n%s\n%s", n, out, errb0)
	}
	// kapalı özel sağlayıcı: adres sınaması geçmezse açılmaz
	_, errb = f.expectCode(1, "providers", "enable", "bad")
	if p, _ := f.h.app.Config().Provider("bad"); p.Enabled {
		t.Error("provider with a failing address must not be enabled")
	}

	// anahtar: argümandan ASLA; stdin'den okunur
	f.expectCode(2, "providers", "set-key", "fake-openai", "sk-argv-secret")
	secret := "sk-test-not-a-real-key-9876"
	code, out2, errb2 := f.runWith(func(e *cli.Env) { e.Stdin = strings.NewReader(secret + "\n") }, "providers", "set-key", "fake-openai")
	if code != 0 {
		t.Fatalf("set-key: %d %s", code, errb2)
	}
	if strings.Contains(out2+errb2, secret) {
		t.Fatal("provider key echoed")
	}
	contains(t, out2, "Key for fake-openai saved")

	if _, _, ok, _ := f.h.st.ProviderSecret("fake-openai"); !ok {
		t.Fatal("key not stored")
	}
	// terminalde ekosuz istemden
	code, out3, errb3 := f.runWith(func(e *cli.Env) {
		e.StdinIsTerminal = true
		e.ReadPassword = func() (string, error) { return "sk-prompted-key-5555", nil }
	}, "providers", "set-key", "fake-openai")
	if code != 0 || strings.Contains(out3+errb3, "sk-prompted-key-5555") {
		t.Fatalf("prompted set-key: %d %s %s", code, out3, errb3)
	}
	// boş anahtar reddedilir
	code, _, _ = f.runWith(func(e *cli.Env) { e.Stdin = strings.NewReader("  \n") }, "providers", "set-key", "fake-openai")
	if code != 1 {
		t.Fatalf("empty key: %d", code)
	}
	// silme: onay şart
	f.expectCode(2, "providers", "delete-key", "fake-openai")
	contains(t, f.ok("providers", "delete-key", "fake-openai", "--yes"), "deleted")
	if _, _, ok, _ := f.h.st.ProviderSecret("fake-openai"); ok {
		t.Fatal("key not deleted")
	}
	// --json
	m := f.json("providers")
	if _, ok := m["providers"].([]any); !ok {
		t.Fatalf("providers --json: %v", m)
	}
}

// Ham "stored" anahtar kaynağı çevrilir; "env:DEĞİŞKEN" olduğu gibi kalır.
func TestCLIProviderKeySourceTranslated(t *testing.T) {
	f := newCLIFix(t, true)
	if err := f.h.app.Update(func(c *config.Config) error {
		c.Providers = append(c.Providers, config.Provider{ID: "stor", Name: "Stor", Kind: "custom",
			BaseURL: "https://stor.example/v1", OpenAIBaseURL: "https://stor.example/v1", AuthStyle: "bearer", Enabled: false,
			SourceURL: "https://example.invalid", VerifiedAt: config.VerifiedAt})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	code, _, errb := f.runWith(func(e *cli.Env) { e.Stdin = strings.NewReader("sk-test-stor-key-1234\n") }, "providers", "set-key", "stor")
	if code != 0 {
		t.Fatalf("set-key: %d %s", code, errb)
	}
	_, trOut, _ := f.run("--lang", "tr", "providers")
	if !strings.Contains(trOut, "kayıtlı") || strings.Contains(trOut, "stored") || !strings.Contains(trOut, "env:FAKE_OPENAI_KEY") {
		t.Errorf("tr list:\n%s", trOut)
	}
	contains(t, f.ok("providers"), "stored", "env:FAKE_OPENAI_KEY")
}

func TestCLIProviderEnableCustomTestsAddressFirst(t *testing.T) {
	f := newCLIFix(t, true)
	// custom sağlayıcı kapalı iken açılırsa önce adres sınanır; sınama geçerse açılır
	if err := f.h.app.Update(func(c *config.Config) error {
		for i := range c.Providers {
			if c.Providers[i].ID == "fake-anthropic" {
				c.Providers[i].Enabled = false
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	before := f.hitCount("POST /admin/api/providers/fake-anthropic/test")
	f.ok("providers", "enable", "fake-anthropic")
	if f.hitCount("POST /admin/api/providers/fake-anthropic/test") != before+1 {
		t.Error("custom provider enable must test the address first")
	}
	if p, _ := f.h.app.Config().Provider("fake-anthropic"); !p.Enabled {
		t.Error("custom provider not enabled")
	}
}

func TestCLIModelsAndRoutes(t *testing.T) {
	f := newCLIFix(t, true)
	out := f.ok("models")
	contains(t, out, "fake-cheap", "fake-alt", "fake-anthropic-model", "ID")
	contains(t, f.ok("models", "disable", "fake-alt"), "Model disabled")
	out = f.ok("models")
	if strings.Contains(out, "fake-alt") {
		t.Errorf("disabled model must be hidden by default:\n%s", out)
	}
	contains(t, out, "1 disabled models hidden")
	contains(t, f.ok("models", "--all"), "fake-alt", "off")
	contains(t, f.ok("models", "--provider", "fake-anthropic"), "fake-anthropic-model")
	if strings.Contains(f.ok("models", "--provider", "fake-anthropic"), "fake-cheap") {
		t.Error("provider filter ignored")
	}
	contains(t, f.ok("models", "enable", "fake-alt"), "Model enabled")
	if m, ok := f.h.app.Config().Model("fake-alt"); !ok || !m.Enabled || m.AutoDisabled {
		t.Fatalf("model state after enable: %+v", m)
	}
	// diğer model alanları geri yazımda bozulmamalı
	if m, _ := f.h.app.Config().Model("fake-cheap"); m.ContextWindow != 1_000_000 || m.Price.InputPerMTok != 2 || len(m.Capabilities) == 0 {
		t.Fatalf("model fields damaged by round trip: %+v", m)
	}
	_, errb := f.expectCode(1, "models", "enable", "yok/yok")
	contains(t, errb, "model not found")

	// yönlendirmeler
	if err := f.h.app.Update(func(c *config.Config) error {
		c.Routing.Routes = []config.CustomRoute{{Name: "Hızlı Yol", Mode: "round_robin", Models: []string{"fake-cheap", "fake-alt"}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	out = f.ok("routes")
	contains(t, out, "Default quality: dengeli", "Hızlı Yol", "round_robin", "NAME")
	out = f.ok("routes", "show", "hızlı yol")
	contains(t, out, "Hızlı Yol", "Mode: round_robin", "1. fake-cheap", "2. fake-alt")
	_, errb = f.expectCode(1, "routes", "show", "yok")
	contains(t, errb, "no such route")
	f.expectCode(2, "routes", "show")
}

func TestCLIRequests(t *testing.T) {
	f := newCLIFix(t, true)
	contains(t, f.ok("requests"), "No requests recorded")
	f.seedRequests(4)
	out := f.ok("requests", "--limit", "3")
	contains(t, out, "TIME", "fake-cheap", "ok")
	if n := strings.Count(out, "fake-cheap"); n != 3 {
		t.Errorf("--limit 3 printed %d rows:\n%s", n, out)
	}
	m := f.json("requests", "--limit", "2")
	reqs := m["requests"].([]any)
	if len(reqs) != 2 {
		t.Fatalf("requests --json: %v", m)
	}
	id := reqs[0].(map[string]any)["id"].(string)
	out = f.ok("requests", "show", id)
	contains(t, out, id, "fake-openai/fake-cheap", "Tokens", "Duration")
	if sm := f.json("requests", "show", id); sm["request"] == nil {
		t.Fatalf("requests show --json: %v", sm)
	}
	_, errb := f.expectCode(1, "requests", "show", "yok-boyle-id")
	contains(t, errb, "request not found")
	// hata süzgeci: hepsi başarılı → boş
	contains(t, f.ok("requests", "--errors"), "No requests recorded")
	f.expectCode(2, "requests", "--limit", "abc")
}

func TestCLISettingsAndSharing(t *testing.T) {
	f := newCLIFix(t, true)
	out := f.ok("settings")
	contains(t, out, "Language", "Default quality", "UI mode", "dengeli", "basic")
	contains(t, f.ok("settings", "set", "ui-mode", "advanced"), "ui-mode = advanced")
	if f.h.app.Config().UIMode != "advanced" {
		t.Fatal("ui-mode not saved")
	}
	f.ok("settings", "set", "default-tier", "en-iyi")
	if f.h.app.Config().Routing.DefaultTier != "en-iyi" {
		t.Fatal("default tier not saved")
	}
	_, errb := f.expectCode(1, "settings", "set", "default-tier", "bogus")
	contains(t, errb, "tier must be")
	f.ok("settings", "set", "language", "tr")
	if f.h.app.Config().Language != "tr" {
		t.Fatal("language not saved")
	}
	f.expectCode(2, "settings", "set", "language", "de")
	f.expectCode(2, "settings", "set", "ui-mode")
	f.expectCode(2, "settings", "set", "theme", "x")
	if m := f.json("settings", "get"); m["language"] == nil {
		t.Fatalf("settings --json: %v", m)
	}

	contains(t, f.ok("sharing"), "Sharing is off")
	// paylaşımı aç (anahtar var), sonra CLI ile kapat
	if err := f.h.app.Update(func(c *config.Config) error { c.Sharing.Mode = "network"; return nil }); err != nil {
		t.Fatal(err)
	}
	contains(t, f.ok("sharing", "status"), "network")
	contains(t, f.ok("sharing", "off"), "Sharing switched off")
	if f.h.app.Config().Sharing.Mode != "off" {
		t.Fatal("sharing not switched off")
	}
}

func TestCLIBackupExport(t *testing.T) {
	f := newCLIFix(t, true)
	dir := t.TempDir()
	path := filepath.Join(dir, "yedek.json")
	code, out, errb := f.run("backup", "export", path)
	if code != 0 {
		t.Fatalf("export: %d %s", code, errb)
	}
	contains(t, errb, "PLAIN TEXT")
	contains(t, out, "Backup written")
	fi, err := os.Stat(path)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("backup file: %v %v", fi, err)
	}
	b, _ := os.ReadFile(path)
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil || m["format"] != "tekno-llm-router-backup" {
		t.Fatalf("backup content: %v %v", err, m["format"])
	}
	_, errb = f.expectCode(1, "backup", "export", path)
	contains(t, errb, "already exists")
	f.ok("backup", "export", path, "--yes")
	f.expectCode(2, "backup")
	// stdout'a
	code, out, _ = f.run("backup", "export", "-")
	if code != 0 || !strings.Contains(out, "tekno-llm-router-backup") {
		t.Fatalf("export to stdout: %d", code)
	}
}

func TestCLIBackupImport(t *testing.T) {
	f := newCLIFix(t, true)
	path := filepath.Join(t.TempDir(), "yedek.json")
	f.ok("backup", "export", path)
	var m map[string]any
	b, _ := os.ReadFile(path)
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	cfg := m["config"].(map[string]any)
	prov := cfg["providers"].([]any)[0].(map[string]any)
	prov["name"] = "Ithal Edilen"
	cfg["routing"].(map[string]any)["idle_minutes"] = 33
	m["provider_keys"] = map[string]any{prov["id"].(string): "sk-test-uydurma-anahtar"}
	b, _ = json.Marshal(m)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	before := f.h.app.Config().Routing.IdleMinutes

	// merge (varsayılan): dosyadaki sağlayıcı gelir, genel ayarlar korunur
	out := f.ok("backup", "import", path)
	contains(t, out, "Imported")
	contains(t, out, "1 provider key")
	got := f.h.app.Config()
	if got.Providers[0].Name != "Ithal Edilen" || got.Routing.IdleMinutes != before {
		t.Fatalf("merge: name=%q idle=%d", got.Providers[0].Name, got.Routing.IdleMinutes)
	}
	// replace: onaysız terminal dışında çalışmaz
	f.expectCode(2, "backup", "import", path, "--replace")
	if f.h.app.Config().Routing.IdleMinutes != before {
		t.Fatal("replace without confirmation must change nothing")
	}
	f.ok("backup", "import", path, "--replace", "--yes")
	if n := f.h.app.Config().Routing.IdleMinutes; n != 33 {
		t.Fatalf("replace: idle=%d", n)
	}
	// kullanım ve bozuk dosya
	f.expectCode(2, "backup", "import")
	f.expectCode(1, "backup", "import", path+".yok")
	bad := filepath.Join(t.TempDir(), "bozuk.json")
	_ = os.WriteFile(bad, []byte("{bozuk"), 0o600)
	f.expectCode(1, "backup", "import", bad)
	// yedek olmayan JSON: ham Go hatası değil, çevrilmiş ileti
	for _, body := range []string{`{}`, `null`, `[]`, `{"name":"pkg","version":"1.0.0"}`, `{"format":"tekno-llm-router-backup"}`, `{"format":"tekno-llm-router-backup","config":{"providers":"x"}}`} {
		_ = os.WriteFile(bad, []byte(body), 0o600)
		_, errb := f.expectCode(1, "backup", "import", bad)
		contains(t, errb, "is not a valid backup file")
	}
	// UTF-8 BOM'lu dosya kabul edilir
	_ = os.WriteFile(bad, append([]byte("\ufeff"), b...), 0o600)
	f.ok("backup", "import", bad)
}

func TestCLIPasswordLoginLogoutAndAPI(t *testing.T) {
	f := newCLIFix(t, true)
	f.expectCode(2, "password") // terminal yok
	seq := []string{f.password, "yeni-parola-12345", "yeni-parola-12345"}
	i := 0
	code, out, errb := f.runWith(func(e *cli.Env) {
		e.StdinIsTerminal = true
		e.ReadPassword = func() (string, error) { v := seq[i]; i++; return v, nil }
	}, "password")
	if code != 0 || !strings.Contains(out, "password changed") {
		t.Fatalf("password: %d %s %s", code, out, errb)
	}
	for _, s := range seq {
		if strings.Contains(out+errb, s) {
			t.Fatal("password echoed")
		}
	}
	// eşleşmeyen yeni parola
	seq = []string{"yeni-parola-12345", "baska-parola-12345", "farkli-parola-1234"}
	i = 0
	code, _, errb = f.runWith(func(e *cli.Env) {
		e.StdinIsTerminal = true
		e.ReadPassword = func() (string, error) { v := seq[i]; i++; return v, nil }
	}, "password")
	if code != 1 || !strings.Contains(errb, "do not match") {
		t.Fatalf("mismatch: %d %s", code, errb)
	}
	// yeni parola geçerli, eskisi değil
	f.env["LLM_ROUTER_ADMIN_PASSWORD"] = "yeni-parola-12345"
	os.Remove(filepath.Join(f.dataDir, "cli-session.json"))
	f.ok("--url", f.ts.URL, "status")
	f.env["LLM_ROUTER_ADMIN_PASSWORD"] = f.password
	os.Remove(filepath.Join(f.dataDir, "cli-session.json"))
	f.expectCode(4, "--url", f.ts.URL, "status")

	// logout: sunucu oturumu ve yerel önbellek silinir
	delete(f.env, "LLM_ROUTER_ADMIN_PASSWORD")
	f.ok("login")
	cookie := f.cachedCookie()
	contains(t, f.ok("logout"), "Logged out")
	if _, err := os.Stat(filepath.Join(f.dataDir, "cli-session.json")); err == nil {
		t.Error("session cache not removed")
	}
	if _, ok, _ := f.h.st.AdminSession(secure.HashToken(cookie)); ok {
		t.Error("server session still valid after logout")
	}
	contains(t, f.ok("logout"), "No saved session")

	// ham API
	out = f.ok("api", "GET", "overview")
	contains(t, out, `"version"`)
	out = f.ok("api", "POST", "/admin/api/people", "--data", `{"name":"ham","kind":"app"}`)
	contains(t, out, `"api_key"`)
	_, errb = f.expectCode(1, "api", "GET", "/admin/api/yok")
	contains(t, errb, "HTTP 404")
	f.expectCode(2, "api", "GET")
	f.expectCode(2, "api", "FETCH", "overview")
	f.expectCode(2, "api", "POST", "people", "--data", "{bozuk")
	// --data @dosya
	df := filepath.Join(t.TempDir(), "body.json")
	_ = os.WriteFile(df, []byte(`{"name":"dosyadan","kind":"app"}`), 0o600)
	contains(t, f.ok("api", "POST", "people", "--data", "@"+df), "api_key")
	contains(t, f.ok("keys", "list"), "dosyadan")
}

func TestCLIHelpUsageAndTUI(t *testing.T) {
	f := newCLIFix(t, true)
	f.ts.Close() // yardım ağa dokunmamalı
	out := f.ok("help")
	contains(t, out, "Commands:", "Exit codes")
	contains(t, f.ok("help", "keys"), "keys add <name>")
	contains(t, f.ok("keys", "--help"), "keys add <name>")
	contains(t, f.ok("--lang", "tr", "help"), "Komutlar:", "Çıkış kodları")
	f.expectCode(2, "help", "yok")
	f.expectCode(2, "nope")
	f.expectCode(2, "status", "--bogus")
	f.expectCode(2, "--lang", "de", "status")
	if out := f.ok("version"); strings.TrimSpace(out) != "test" {
		t.Errorf("version: %q", out)
	}
	out, errb := f.expectCode(1, "tui")
	contains(t, out+errb, "not available yet")
}

func TestCLIJSONNeverColoursAndPipesAreNotTruncated(t *testing.T) {
	f := newCLIFix(t, true)
	f.ok("keys", "add", strings.Repeat("çok-uzun-ad-", 12))
	code, out, _ := f.runWith(func(e *cli.Env) { e.StdoutIsTerminal = false; e.Width = 40 }, "keys", "list")
	if code != 0 || !strings.Contains(out, strings.Repeat("çok-uzun-ad-", 12)) {
		t.Fatalf("piped table was truncated:\n%s", out)
	}
	if strings.Contains(out, "\x1b[") {
		t.Error("ANSI colour in non-terminal output")
	}
	// terminalde: renk var, ama NO_COLOR ile kapanır; satırlar genişliğe sığar
	code, out, _ = f.runWith(func(e *cli.Env) { e.StdoutIsTerminal = true; e.Width = 60 }, "keys", "list")
	if code != 0 || !strings.Contains(out, "\x1b[") {
		t.Fatalf("terminal output should be coloured:\n%q", out)
	}
	f.env["NO_COLOR"] = "1"
	code, out, _ = f.runWith(func(e *cli.Env) { e.StdoutIsTerminal = true; e.Width = 60 }, "keys", "list")
	if strings.Contains(out, "\x1b[") {
		t.Error("NO_COLOR ignored")
	}
	for _, l := range strings.Split(out, "\n") {
		if n := len([]rune(l)); n > 60 {
			t.Errorf("line wider than the terminal (%d): %q", n, l)
		}
	}
}

// Modeller kataloğu API'sinin CLI'nin yazdığı biçimi sunucu doğrulamasından geçmeli
// (round-trip): core.Model alanları sayısal olarak bozulmadan korunur.
func TestCLIModelRoundTripKeepsPriceTiers(t *testing.T) {
	f := newCLIFix(t, true)
	if err := f.h.app.Update(func(c *config.Config) error {
		c.Models[0].Price.Tiers = []core.PriceTier{{UpTo: 200000, InputPerMTok: 3, OutputPerMTok: 15}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.ok("models", "disable", "fake-alt")
	m, _ := f.h.app.Config().Model(f.h.app.Config().Models[0].ID)
	if len(m.Price.Tiers) != 1 || m.Price.Tiers[0].UpTo != 200000 || m.Price.Tiers[0].OutputPerMTok != 15 {
		t.Fatalf("price tiers lost in round trip: %+v", m.Price)
	}
}

// Events: SSE akışı hello, health ve request olaylarını verir; oturum yoksa bir kez
// yeniden giriş yapılır; bağlam iptal edilince kanal kapanır.
func TestClientEventsStream(t *testing.T) {
	f := newCLIFix(t, true)
	c := cli.NewClient(f.ts.URL, nil)
	relogins := 0
	c.Reauth = func(ctx context.Context) error {
		relogins++
		res, err := c.LoginPassword(ctx, f.password)
		if err != nil {
			return err
		}
		c.SetSession(res.Cookie, res.CSRF)
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch, err := c.Events(ctx) // oturum yok → 401 → yeniden giriş → akış açılır
	if err != nil {
		t.Fatal(err)
	}
	if relogins != 1 {
		t.Fatalf("relogins = %d", relogins)
	}
	next := func() cli.Event {
		t.Helper()
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatal("event channel closed early")
			}
			return ev
		case <-time.After(5 * time.Second):
			t.Fatal("no event within 5s")
		}
		return cli.Event{}
	}
	if ev := next(); ev.Type != "hello" {
		t.Fatalf("first event %q", ev.Type)
	}
	f.h.app.Bus.Publish("health", map[string]any{"model": "fake-cheap", "failures": 2})
	ev := next()
	if ev.Type != "health" || !strings.Contains(string(ev.Data), `"failures":2`) {
		t.Fatalf("health event: %s %s", ev.Type, ev.Data)
	}
	f.seedRequests(1)
	ev = next()
	if ev.Type != "request" {
		t.Fatalf("request event: %s", ev.Type)
	}
	rec, err := ev.Request()
	if err != nil || rec.Model != "fake-cheap" || rec.Status != "ok" {
		t.Fatalf("request event body: %+v %v", rec, err)
	}
	cancel()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return
			}
		case <-deadline:
			t.Fatal("channel not closed after cancel")
		}
	}
}

// Tipli istemci yöntemleri: sunucudan ham haritalarla gidip gelen alanlar korunur.
func TestClientTypedMethods(t *testing.T) {
	f := newCLIFix(t, true)
	ctx := context.Background()
	c := cli.NewClient(f.ts.URL, nil)
	res, err := c.LoginToken(ctx, mustRead(t, filepath.Join(f.dataDir, "cli.token")))
	if err != nil {
		t.Fatal(err)
	}
	c.SetSession(res.Cookie, res.CSRF)
	me, err := c.Me(ctx)
	if err != nil || !me.Authenticated || me.DataDir != f.dataDir {
		t.Fatalf("me: %+v %v", me, err)
	}
	cp, err := c.CreatePerson(ctx, "tipli")
	if err != nil || !strings.HasPrefix(cp.APIKey, "llmr_") {
		t.Fatalf("create: %+v %v", cp, err)
	}
	if k, err := c.RevealPersonKey(ctx, cp.Person.ID); err != nil || k != cp.APIKey {
		t.Fatalf("reveal: %q %v", k, err)
	}
	if _, err := c.SetPersonEnabled(ctx, cp.Person.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := c.DeletePerson(ctx, cp.Person.ID); err != nil {
		t.Fatal(err)
	}
	var ae *cli.APIError
	if _, err := c.DeletePerson(ctx, cp.Person.ID); !errors.As(err, &ae) || ae.Status != 404 {
		t.Fatalf("second delete: %v", err)
	}
	if _, _, err := c.MasterKey(ctx, false); err != nil {
		t.Fatal(err)
	}
	ri, err := c.Routing(ctx)
	if err != nil || ri.DefaultTier != "dengeli" || ri.Routing["rules"] == nil {
		t.Fatalf("routing: %+v %v", ri, err)
	}
	if err := c.PutDefaultTier(ctx, "ekonomik"); err != nil {
		t.Fatal(err)
	}
	// tüm yönlendirmeyi geri yazmak kuralları bozmaz
	ri, _ = c.Routing(ctx)
	if err := c.PutRouting(ctx, ri.Routing); err != nil {
		t.Fatal(err)
	}
	if f.h.app.Config().Routing.DefaultTier != "ekonomik" || len(f.h.app.Config().Routing.Rules) == 0 {
		t.Fatal("routing round trip damaged the config")
	}
	o, err := c.Overview(ctx)
	if err != nil || o.Version != "test" || len(o.DailySeries) == 0 {
		t.Fatalf("overview: %+v %v", o.Version, err)
	}
	st, err := c.Sharing(ctx)
	if err != nil || st.Mode != "off" {
		t.Fatalf("sharing: %+v %v", st, err)
	}
	if err := c.Logout(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.Logout(ctx); err != nil { // zaten düşmüş oturum hata sayılmaz
		t.Fatalf("second logout: %v", err)
	}
	if _, err := c.Me(ctx); !errors.As(err, &ae) || ae.Status != 401 {
		t.Fatalf("me after logout: %v", err)
	}
	var ce *cli.ConnError
	f.ts.Close()
	if _, err := c.Overview(ctx); !errors.As(err, &ce) {
		t.Fatalf("closed server must give ConnError, got %v", err)
	}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

// Taze kurulum: parola yokken `password` komutu mevcut parolayı sormaz, ilk parolayı belirler;
// jeton oturumu parolasız da çalışır; sonra normal giriş yeni parolayla yapılır.
func TestCLIPasswordFirstRunSetup(t *testing.T) {
	f := newCLIFixPW(t, true, false)
	if code, out, errb := f.run("status"); code != 0 {
		t.Fatalf("parolasız kurulumda jetonla komut çalışmalı: %d %s %s", code, out, errb)
	}
	seq := []string{"ilk-kurulum-parolasi-1", "ilk-kurulum-parolasi-1"} // yalnız yeni + tekrar
	i := 0
	code, out, errb := f.runWith(func(e *cli.Env) {
		e.StdinIsTerminal = true
		e.ReadPassword = func() (string, error) { v := seq[i]; i++; return v, nil }
	}, "password")
	if code != 0 || !strings.Contains(out, "password set") {
		t.Fatalf("ilk kurulum: %d %s %s", code, out, errb)
	}
	if i != 2 {
		t.Fatalf("mevcut parola sorulmamalı, %d kez soruldu", i)
	}
	if c, _, _ := rawLogin(t, f.ts.URL, `{"password":"ilk-kurulum-parolasi-1"}`); c != 200 {
		t.Fatalf("yeni parolayla giriş: %d", c)
	}
	// Artık parola var: aynı komut değiştirme akışına döner (mevcut parola da sorulur).
	seq = []string{"ilk-kurulum-parolasi-1", "ikinci-parola-12345", "ikinci-parola-12345"}
	i = 0
	code, out, errb = f.runWith(func(e *cli.Env) {
		e.StdinIsTerminal = true
		e.ReadPassword = func() (string, error) { v := seq[i]; i++; return v, nil }
	}, "password")
	if code != 0 || !strings.Contains(out, "password changed") || i != 3 {
		t.Fatalf("değiştirme: %d %s %s (soru=%d)", code, out, errb, i)
	}
}

// Jeton dosyası okunamıyorsa (örn. CLI başka veri klasörüne bakıyor) ve parola henüz
// yoksa `password` komutu hiç giriş istemeden ilk parolayı belirler (eskiden önce
// "Yönetim parolası" sorar, sonra "llm-router password çalıştırın" derdi).
func TestCLIPasswordFirstRunWithoutToken(t *testing.T) {
	f := newCLIFixPW(t, false, false)
	seq := []string{"ilk-kurulum-parolasi-1", "ilk-kurulum-parolasi-1"} // yalnız yeni + tekrar
	i := 0
	code, out, errb := f.runWith(func(e *cli.Env) {
		e.StdinIsTerminal = true
		e.ReadPassword = func() (string, error) { v := seq[i]; i++; return v, nil }
	}, "password")
	if code != 0 || !strings.Contains(out, "password set") {
		t.Fatalf("jetonsuz ilk kurulum: %d %s %s", code, out, errb)
	}
	if i != 2 {
		t.Fatalf("giriş/mevcut parola sorulmamalı, %d kez soruldu", i)
	}
	if c, _, _ := rawLogin(t, f.ts.URL, `{"password":"ilk-kurulum-parolasi-1"}`); c != 200 {
		t.Fatalf("yeni parolayla giriş: %d", c)
	}
}

// Parola yok ve jeton da yoksa diğer komutlar parola sormaz; `llm-router password`
// komutunu gösterir (o komut girişsiz çalışır).
func TestCLINoPasswordNoTokenDoesNotPrompt(t *testing.T) {
	f := newCLIFixPW(t, false, false)
	code, _, errb := f.runWith(func(e *cli.Env) {
		e.StdinIsTerminal = true
		e.ReadPassword = func() (string, error) {
			t.Error("parola yokken giriş parolası istenmemeli")
			return "x", nil
		}
	}, "status")
	if code != 4 || !strings.Contains(errb, "llm-router password") {
		t.Fatalf("beklenen çıkış 4 ve yönlendirme: %d %s", code, errb)
	}
}

// Eski sunucuda /admin/api/setup yoktur (401 döner): giriş sırası bundan etkilenmez,
// yeniden giriş döngüsüne de girmez.
func TestCLIOldServerWithoutSetupEndpoint(t *testing.T) {
	f := newCLIFixPW(t, false, true)
	f.mu.Lock()
	f.hook = func(w http.ResponseWriter, r *http.Request, _ []byte) bool {
		if r.Method == "GET" && r.URL.Path == "/admin/api/setup" {
			w.WriteHeader(http.StatusUnauthorized)
			return true
		}
		return false
	}
	f.mu.Unlock()
	f.env["LLM_ROUTER_ADMIN_PASSWORD"] = f.password
	if code, out, errb := f.run("status"); code != 0 {
		t.Fatalf("eski sunucu taklidi: %d %s %s", code, out, errb)
	}
}
