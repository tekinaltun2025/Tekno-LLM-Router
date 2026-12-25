package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/quota"
	"github.com/tekinaltun/llm-router/internal/state"
)

// isolateQuota: gerçek ~/.claude, bl ve ağ hiçbir testte kullanılmasın; paket önbellekleri sıfırlansın.
func isolateQuota(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", t.TempDir())
	reset := func() {
		claudeMu.Lock()
		claudeCache = claudeQuota{}
		claudeMu.Unlock()
		ccMu.Lock()
		ccCache = extQuota{}
		ccMu.Unlock()
		bailMu.Lock()
		bailCache = extQuota{}
		bailMu.Unlock()
	}
	reset()
	t.Cleanup(reset)
	return home
}

func adminSession(t *testing.T, app *state.App, h http.Handler) (cookie, csrf string) {
	t.Helper()
	rec := setupCall(t, h, "POST", "/admin/api/setup", `{"password":"`+setupPW+`"}`)
	var out struct {
		CSRF string `json:"csrf"`
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("kurulum: %d %s", rec.Code, rec.Body)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == "llmr_admin" {
			cookie = c.Value
		}
	}
	return cookie, out.CSRF
}

func authCall(h http.Handler, method, path, body, cookie, csrf string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = "127.0.0.1:8788"
	req.RemoteAddr = "127.0.0.1:50000"
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: "llmr_admin", Value: cookie})
	}
	if csrf != "" {
		req.Header.Set("X-Admin-CSRF", csrf)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

type quotasOut struct {
	Auto struct {
		Interval int    `json:"interval_minutes"`
		LastRun  string `json:"last_run"`
	} `json:"auto"`
	Providers []map[string]any `json:"providers"`
}

func (q quotasOut) provider(t *testing.T, id string) map[string]any {
	t.Helper()
	for _, p := range q.Providers {
		if p["id"] == id {
			return p
		}
	}
	t.Fatalf("sağlayıcı yok: %s (%v)", id, q.Providers)
	return nil
}

func TestQuotasContract(t *testing.T) {
	isolateQuota(t)
	app, srv := testApp(t)
	const secret = "sk-cok-gizli-anahtar-123"
	t.Setenv("QUOTA_TEST_KEY", secret)
	if err := app.Update(func(c *config.Config) error {
		c.Providers[provIdx(c, "custom-test")].EnvVar = "QUOTA_TEST_KEY"
		c.Providers = append(c.Providers,
			config.Provider{ID: "plain", Name: "Plain", Kind: "openai", BaseURL: "http://127.0.0.1:2/v1", AuthStyle: "none", AllowPrivate: true, Enabled: true},
			config.Provider{ID: "off", Name: "Off", Kind: "openai", BaseURL: "http://127.0.0.1:3/v1", AuthStyle: "none", AllowPrivate: true},
			config.Provider{ID: "remote", Name: "Remote", Kind: "openai", BaseURL: "https://api.example.invalid/v1", AuthStyle: "none", Enabled: true})
		paid := c.Models[0]
		paid.ID, paid.ProviderID, paid.UpstreamID = "remote/paid", "remote", "paid"
		paid.Price.InputPerMTok, paid.Price.OutputPerMTok = 1, 2
		free := paid
		free.ID, free.UpstreamID, free.Free = "remote/free", "free", true
		// Kapalı modelin sınıfı sayılmaz (tek modeli kapalı "plain" sınıfsız kalır).
		off := paid
		off.ID, off.ProviderID, off.UpstreamID, off.Enabled = "plain/off", "plain", "off", false
		c.Models = append(c.Models, paid, free, off)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	app.Quota.Register(func(p config.Provider) bool { return p.ID == "remote" },
		func(context.Context, config.Provider) quota.Snapshot {
			zero, pct := 0.0, 95.0
			return quota.Snapshot{Status: quota.StatusOK, FreeModels: []string{}, Windows: []quota.Window{
				{Key: "balance", Scope: quota.ScopeAll, Remaining: &zero, Unit: "usd"},
				{Key: "week", Scope: quota.ScopeAll, UsedPercent: &pct, Unit: "percent"},
			}}
		})
	h := gatedHandler(t, srv)
	cookie, _ := adminSession(t, app, h)

	get := func(path string) (quotasOut, map[string]json.RawMessage, string) {
		rec := authCall(h, "GET", path, "", cookie, "")
		var out quotasOut
		var raw map[string]json.RawMessage
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil || json.Unmarshal(rec.Body.Bytes(), &raw) != nil {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
		return out, raw, rec.Body.String()
	}

	// İlk sorgudan önce: desteklenen "pending", desteklenmeyen "unsupported".
	before, _, _ := get("/admin/api/quotas")
	if before.Auto.Interval != 10 || before.Auto.LastRun != "" {
		t.Fatalf("auto: %+v", before.Auto)
	}
	if p := before.provider(t, "remote"); p["status"] != "pending" || p["source"] != "api" || p["note"] != "" || p["fetched_at"] != "" {
		t.Fatalf("sorgudan önce: %v", p)
	}
	if p := before.provider(t, "plain"); p["status"] != "unsupported" || p["source"] != "measured" {
		t.Fatalf("sorgudan önce plain: %v", p)
	}

	out, raw, body := get("/admin/api/quotas?refresh=1")
	for _, k := range []string{"claude", "commandcode", "bailian", "manual", "usage", "auto", "providers"} {
		if _, ok := raw[k]; !ok {
			t.Fatalf("anahtar yok: %s", k)
		}
	}
	if _, err := time.Parse(time.RFC3339, out.Auto.LastRun); err != nil {
		t.Fatalf("last_run %q", out.Auto.LastRun)
	}
	for _, p := range out.Providers {
		for _, k := range []string{"id", "name", "billing", "status", "note", "source", "fetched_at", "states", "windows", "free_models", "requests_day", "tokens_day"} {
			if _, ok := p[k]; !ok {
				t.Fatalf("%v: alan yok %s", p["id"], k)
			}
		}
		if p["id"] == "off" {
			t.Fatal("kapalı sağlayıcı listelenmemeli")
		}
		if _, ok := p["windows"].([]any); !ok {
			t.Fatalf("%v: windows dizi olmalı: %v", p["id"], p["windows"])
		}
	}
	c := out.provider(t, "remote")
	st := c["states"].(map[string]any)
	// Yalnız sağlayıcıda gerçekten olan sınıflar: kredi ve ücretsiz; abonelik yok.
	if c["status"] != "ok" || c["source"] != "api" || len(st) != 2 || st["credit"] != "empty" || st["free"] != "unknown" ||
		c["free_models"] != float64(0) || len(c["windows"].([]any)) != 2 || c["fetched_at"] == "" {
		t.Fatalf("remote: %v", c)
	}
	if st := out.provider(t, "claudecode")["states"].(map[string]any); len(st) != 1 || st["subscription"] != "unknown" {
		t.Fatalf("claudecode sınıfları: %v", st)
	}
	// Yerel sağlayıcı kotadan etkilenmez; modeli kapalı olanda da sınıf yoktur.
	for _, id := range []string{"custom-test", "plain"} {
		if st := out.provider(t, id)["states"].(map[string]any); len(st) != 0 {
			t.Fatalf("%s: %v", id, st)
		}
	}
	if p := out.provider(t, "plain"); p["status"] != "unsupported" || p["source"] != "measured" || p["free_models"] != nil || p["note"] != "" {
		t.Fatalf("plain: %v", p)
	}
	// Claude köprüsü: bu HOME'da giriş yok -> login, ağa çıkılmaz.
	if p := out.provider(t, "claudecode"); p["status"] != "login" || p["source"] != "api" || p["billing"] != "" {
		t.Fatalf("claudecode: %v", p)
	}
	if strings.Contains(body, secret) {
		t.Fatal("yanıtta anahtar var")
	}
}

func TestPutQuotaSettings(t *testing.T) {
	isolateQuota(t)
	app, srv := testApp(t)
	h := gatedHandler(t, srv)
	cookie, csrf := adminSession(t, app, h)
	put := func(body, cookie, csrf string) int {
		return authCall(h, "PUT", "/admin/api/quotas/settings", body, cookie, csrf).Code
	}
	if c := put(`{"interval_minutes":30}`, "", ""); c != 401 {
		t.Fatalf("oturumsuz: %d", c)
	}
	if c := put(`{"interval_minutes":30}`, cookie, ""); c != 403 {
		t.Fatalf("CSRF'siz: %d", c)
	}
	for _, bad := range []string{`{"interval_minutes":4}`, `{"interval_minutes":1441}`, `{"interval_minutes":-1}`, `{}`, `{"interval_minutes":null}`, `{"interval_minutes":"10"}`, `x`} {
		if c := put(bad, cookie, csrf); c != 400 {
			t.Fatalf("%s: %d", bad, c)
		}
	}
	if app.Quota.Interval() != 10 {
		t.Fatalf("geçersiz istek aralığı değiştirdi: %d", app.Quota.Interval())
	}
	for _, n := range []int{0, 5, 1440} {
		rec := authCall(h, "PUT", "/admin/api/quotas/settings", `{"interval_minutes":`+itoa(n)+`}`, cookie, csrf)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":true`) || app.Quota.Interval() != n {
			t.Fatalf("%d: %d %s", n, rec.Code, rec.Body)
		}
	}
	rows, err := app.Store.ListAudit(50)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(rows)
	if !strings.Contains(string(b), "quota_interval") {
		t.Fatalf("denetim kaydı yok: %s", b)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestClaudeSource(t *testing.T) {
	run := func(q claudeQuota) quota.Snapshot {
		return claudeSource(func(bool) claudeQuota { return q })(context.Background(), config.Provider{})
	}
	s := run(claudeQuota{OK: true, Windows: []claudeWindow{
		{Key: "five_hour", Utilization: 100, ResetsAt: "2030-01-02T03:04:05.123456+00:00"},
		{Key: "seven_day", Utilization: 42},
		{Key: "seven_day_opus", Utilization: 100},
		{Key: "seven_day_sonnet", Utilization: 1},
	}})
	if s.Status != quota.StatusOK || len(s.Windows) != 4 {
		t.Fatalf("%+v", s)
	}
	for i, want := range []struct {
		key  string
		pct  float64
		info bool
	}{{"five_hour", 100, false}, {"week", 42, false}, {"week_opus", 100, true}, {"week_sonnet", 1, true}} {
		w := s.Windows[i]
		if w.Key != want.key || *w.UsedPercent != want.pct || w.Info != want.info || w.Scope != quota.ScopeAll || w.Unit != "percent" {
			t.Fatalf("%d: %+v", i, w)
		}
	}
	if r := s.Windows[0].ResetsAt; r == nil || r.Year() != 2030 || s.Windows[1].ResetsAt != nil {
		t.Fatalf("sıfırlanma: %v", r)
	}
	if s := run(claudeQuota{Login: true, Error: "giriş yok"}); s.Status != quota.StatusLogin || s.Note != "giriş yok" || len(s.Windows) != 0 {
		t.Fatalf("login: %+v", s)
	}
	if s := run(claudeQuota{Error: "HTTP 500"}); s.Status != quota.StatusError || len(s.Windows) != 0 {
		t.Fatalf("hata: %+v", s)
	}
}

// Kimlik dosyası yokken gerçek okuyucu login der ve ağa çıkmaz.
func TestClaudeFetchWithoutLoginIsLogin(t *testing.T) {
	isolateQuota(t)
	if q := fetchClaudeQuota(true); q.OK || !q.Login {
		t.Fatalf("%+v", q)
	}
}

func TestTokenPlanProviderMatch(t *testing.T) {
	for base, want := range map[string]bool{
		"https://token-plan.ap-southeast-1.maas.aliyuncs.com/compatible-mode/v1": true,
		"https://token-plan.cn-beijing.maas.aliyuncs.com":                        true,
		"https://token-plan.evil.example/v1":                                     false,
		"https://dashscope.aliyuncs.com/v1":                                      false,
		"https://evil.example/token-plan.x.maas.aliyuncs.com":                    false,
		"": false,
	} {
		if got := isTokenPlan(config.Provider{BaseURL: base}); got != want {
			t.Fatalf("%q = %v", base, got)
		}
	}
}

func TestTokenPlanLoginHint(t *testing.T) {
	const plain = "bl auth login --console"
	for base, want := range map[string]string{
		"https://token-plan.ap-southeast-1.maas.aliyuncs.com/compatible-mode/v1": plain + " --console-site international --console-region ap-southeast-1",
		"https://token-plan.cn-beijing.maas.aliyuncs.com/compatible-mode/v1":     plain,
		"https://token-plan.a;id.maas.aliyuncs.com/v1":                           plain, // komuta yabancı metin girmez
		"https://token-plan.maas.aliyuncs.com/v1":                                plain,
		"": plain,
	} {
		if got := tokenPlanLoginHint(config.Provider{BaseURL: base}); got != want {
			t.Fatalf("%q = %q", base, got)
		}
	}
}

// Alibaba paneli de aynı ipucunu verir.
func TestQuotasBailianHintFollowsProviderRegion(t *testing.T) {
	isolateQuota(t)
	app, srv := testApp(t)
	if err := app.Update(func(c *config.Config) error {
		c.Providers = append(c.Providers, config.Provider{ID: "tp", Name: "TP", Kind: "openai",
			BaseURL: "https://token-plan.ap-southeast-1.maas.aliyuncs.com/compatible-mode/v1", AuthStyle: "bearer", Enabled: true})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	srv.getQuotas(rec, httptest.NewRequest("GET", "/admin/api/quotas", nil), sessionCtx{})
	var out struct {
		Bailian extQuota `json:"bailian"`
	}
	if json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.Bailian.State != "missing" || !strings.HasSuffix(out.Bailian.Hint, "--console-region ap-southeast-1") {
		t.Fatalf("%+v", out.Bailian)
	}
}

// fakeBL, $HOME/.local/bin/bl yerine geçer; PATH boş olduğundan yalnız kabuk yerleşikleri kullanılır.
func fakeBL(t *testing.T, home, tokenPlan string) {
	t.Helper()
	dir := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nif [ \"$2\" = token-plan ]; then printf '%s' '" + tokenPlan + "'; else printf '%s' '{\"total\":5}'; fi\n"
	if err := os.WriteFile(filepath.Join(dir, "bl"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
}

func TestTokenPlanSource(t *testing.T) {
	home := isolateQuota(t)
	run := func() quota.Snapshot {
		bailMu.Lock()
		bailCache = extQuota{}
		bailMu.Unlock()
		return tokenPlanSource(context.Background(), config.Provider{})
	}

	if s := run(); s.Status != quota.StatusLogin || !strings.Contains(s.Note, "bl auth login") || len(s.Windows) != 0 {
		t.Fatalf("bl yok: %+v", s)
	}

	fakeBL(t, home, `{"data":{"DataV2":{"data":{"data":{"hasQuotaData":true,"per5HourPercentage":0.99996,"per5HourResetTime":1900000000000,"per1WeekPercentage":1,"per1WeekResetTime":1900000000,"per1MonthPercentage":0.25}}}}}`)
	s := run()
	got := map[string]quota.Window{}
	for _, w := range s.Windows {
		got[w.Key] = w
	}
	if s.Status != quota.StatusOK || len(got) != 3 {
		t.Fatalf("%+v", s)
	}
	// Yuvarlama yok: %99,996 bitmiş sayılmaz.
	if w := got["five_hour"]; *w.UsedPercent >= 100 || w.ResetsAt == nil || w.ResetsAt.Unix() != 1900000000 || w.Scope != quota.ScopeAll {
		t.Fatalf("5 saat: %+v", w)
	}
	if w := got["week"]; *w.UsedPercent != 100 || w.ResetsAt == nil || w.ResetsAt.Unix() != 1900000000 {
		t.Fatalf("hafta: %+v", w)
	}
	if w := got["month"]; *w.UsedPercent != 25 || w.ResetsAt != nil {
		t.Fatalf("ay: %+v", w)
	}

	for name, body := range map[string]string{
		"veri yok":         `{"hasQuotaData":false,"per5HourPercentage":0}`,
		"karışık ölçek":    `{"per5HourPercentage":1,"per1WeekPercentage":45}`,
		"tanınmayan biçim": `{"usage":{"percent":100}}`,
		"çelişen kopyalar": `{"seats":[{"per5HourPercentage":1},{"per5HourPercentage":0.1}]}`,
		"hata":             `{"error":{"message":"boom"}}`,
	} {
		fakeBL(t, home, body)
		if s := run(); len(s.Windows) != 0 || s.Status != quota.StatusOK || s.Note == "" {
			t.Fatalf("%s: %+v", name, s)
		}
	}
	for _, body := range []string{
		`{"error":{"message":"missing console access token"}}`,
		`{"errorCode":"ConsoleNotLogined"}`,
	} {
		fakeBL(t, home, body)
		if s := run(); s.Status != quota.StatusLogin || !strings.Contains(s.Note, "bl auth login") || len(s.Windows) != 0 {
			t.Fatalf("giriş yok: %+v", s)
		}
	}
}

func TestProvidersWoken(t *testing.T) {
	a := config.Provider{ID: "a", BaseURL: "u", Enabled: true}
	off := config.Provider{ID: "a", BaseURL: "u"}
	moved := config.Provider{ID: "a", BaseURL: "v", Enabled: true}
	for name, c := range map[string]struct {
		prev, next []config.Provider
		want       bool
	}{
		"aynı":              {[]config.Provider{a}, []config.Provider{a}, false},
		"açıldı":            {[]config.Provider{off}, []config.Provider{a}, true},
		"yeni":              {nil, []config.Provider{a}, true},
		"adres":             {[]config.Provider{a}, []config.Provider{moved}, true},
		"kapandı":           {[]config.Provider{a}, []config.Provider{off}, false},
		"düzenlendi":        {[]config.Provider{a}, []config.Provider{{ID: "a", BaseURL: "u", Enabled: true, Billing: "credit"}}, true},
		"kapalı düzenlendi": {[]config.Provider{off}, []config.Provider{{ID: "a", BaseURL: "v"}}, false},
	} {
		if got := providersWoken(c.prev, c.next); got != c.want {
			t.Fatalf("%s = %v", name, got)
		}
	}
}

// Tetikleme yalnız gerçek sunucu StartQuota çağırdıysa ağa çıkar; sağlayıcı açılınca hemen sorulur.
func TestEnableProviderRefreshesOnlyWhenStarted(t *testing.T) {
	isolateQuota(t)
	app, srv := testApp(t)
	var calls atomic.Int32
	app.Quota.Register(func(p config.Provider) bool { return p.ID == "q" },
		func(context.Context, config.Provider) quota.Snapshot {
			calls.Add(1)
			return quota.Snapshot{Status: quota.StatusOK}
		})
	if err := app.Update(func(c *config.Config) error {
		c.Providers = append(c.Providers, config.Provider{ID: "q", Name: "Q", Kind: "openai", BaseURL: "http://127.0.0.1:2/v1", AuthStyle: "none", AllowPrivate: true})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	enable := func(on bool) {
		ps := append([]config.Provider{}, app.Config().Providers...)
		for i := range ps {
			if ps[i].ID == "q" {
				ps[i].Enabled = on
			}
		}
		b, _ := json.Marshal(map[string]any{"providers": ps})
		rec := httptest.NewRecorder()
		srv.putProviders(rec, httptest.NewRequest("PUT", "/admin/api/providers", strings.NewReader(string(b))), sessionCtx{})
		if rec.Code != 200 {
			t.Fatalf("putProviders: %d %s", rec.Code, rec.Body)
		}
	}
	enable(true)
	time.Sleep(100 * time.Millisecond)
	if calls.Load() != 0 || !app.Quota.LastRun().IsZero() {
		t.Fatal("döngü başlamadan sorgu yapıldı")
	}
	enable(false)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv.StartQuota(ctx)
	enable(true)
	for deadline := time.Now().Add(3 * time.Second); app.Quota.LastRun().IsZero(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("açılan sağlayıcı sorgulanmadı")
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("sorgu sayısı %d", calls.Load())
	}
	// Aralık 0: kendiliğinden sorgu yok; yalnız yenile düğmesi sorar.
	if err := app.Quota.SetInterval(0); err != nil {
		t.Fatal(err)
	}
	enable(false)
	enable(true)
	time.Sleep(200 * time.Millisecond)
	if calls.Load() != 1 {
		t.Fatalf("aralık 0 iken sorgu yapıldı: %d", calls.Load())
	}
	rec := httptest.NewRecorder()
	srv.getQuotas(rec, httptest.NewRequest("GET", "/admin/api/quotas?refresh=1", nil), sessionCtx{})
	// Invalidate çağrıldığı için son turun 10 saniyeden yeni olması engel değildir.
	if rec.Code != 200 || calls.Load() != 2 {
		t.Fatalf("yenile: %d, sorgu %d", rec.Code, calls.Load())
	}
}
