package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/connect"
	"github.com/tekinaltun/llm-router/internal/core"
	"github.com/tekinaltun/llm-router/internal/devicesig"
	"github.com/tekinaltun/llm-router/internal/proxy"
	"github.com/tekinaltun/llm-router/internal/secure"
	"github.com/tekinaltun/llm-router/internal/store"
)

func countGoroutines(substr string) int {
	buf := make([]byte, 64<<20)
	n := runtime.Stack(buf, true)
	return strings.Count(string(buf[:n]), substr)
}

// Her yapılandırma kaydı yeni bir model-kontrol zamanlayıcısı başlatmamalı.
func TestSchedulerNotStartedPerConfigSave(t *testing.T) {
	h := newHarness(t, opts{withRuntime: true})
	adminBefore := h.rt.Admin
	before := countGoroutines("modelCheckScheduler(")
	for i := 0; i < 5; i++ {
		lang := "en"
		if i%2 == 1 {
			lang = "tr"
		}
		if err := h.app.SetLanguage(lang); err != nil {
			t.Fatal(err)
		}
	}
	if after := countGoroutines("modelCheckScheduler("); after != before {
		t.Fatalf("scheduler goroutines grew: before=%d after=%d", before, after)
	}
	if h.rt.Admin != adminBefore {
		t.Fatal("admin server was replaced on config save")
	}
}

// TestSchedulerStaysConstantWithSchedule uzun senaryodur (V_LONG=1 ile ~4 dk):
// zamanlama açıkken zamanlayıcı sayısı artmamalı.
func TestSchedulerStaysConstantWithSchedule(t *testing.T) {
	if testing.Short() || os.Getenv("V_LONG") == "" {
		t.Skip("long test; set V_LONG=1")
	}
	h := newHarness(t, opts{withRuntime: true})
	if err := h.app.Update(func(c *config.Config) error { c.Features.ModelCheckMinutes = 1; return nil }); err != nil {
		t.Fatal(err)
	}
	base := countGoroutines("modelCheckScheduler(")
	start := time.Now()
	for i := 0; i <= 14; i++ {
		n := countGoroutines("modelCheckScheduler(")
		t.Logf("t=%3.0fs schedulers=%d upstream_test_requests=%d", time.Since(start).Seconds(), n, len(h.fake.requests()))
		if n != base {
			t.Fatalf("schedulers grew: %d -> %d", base, n)
		}
		time.Sleep(15 * time.Second)
	}
}

type modelCheckFixture struct {
	h       *harness
	url     string
	cookies []*http.Cookie
	csrf    string
}

// runCheck, model kontrolünü HTTP uç noktasından başlatıp bitmesini bekler.
func (f *modelCheckFixture) runCheck(t *testing.T) {
	t.Helper()
	resp, b := adminDo(t, "POST", f.url+"/admin/api/models/check", nil, f.cookies, f.csrf)
	if resp.StatusCode != 202 {
		t.Fatalf("start check: %d %s", resp.StatusCode, b)
	}
	deadline := time.Now().Add(30 * time.Second)
	time.Sleep(50 * time.Millisecond)
	for time.Now().Before(deadline) {
		_, b := adminDo(t, "GET", f.url+"/admin/api/models/check", nil, f.cookies, f.csrf)
		var out struct {
			Check struct {
				Running bool `json:"running"`
			} `json:"check"`
		}
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatal(err)
		}
		if !out.Check.Running {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("model check did not finish")
}

func newModelCheckFixture(t *testing.T) *modelCheckFixture {
	h := newHarness(t, opts{})
	// 404 dönen ayrı bir sağlayıcı: kesin ret.
	notFound := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			writeJSON(w, 200, map[string]any{"object": "list", "data": []any{}})
			return
		}
		writeJSON(w, 404, map[string]any{"error": map[string]any{"message": "model not found"}})
	}))
	t.Cleanup(notFound.Close)
	// 400 dönen sağlayıcı: sonda reddi kesin sayılmaz.
	badReq := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			writeJSON(w, 200, map[string]any{"object": "list", "data": []any{}})
			return
		}
		writeJSON(w, 400, map[string]any{"error": map[string]any{"message": "unsupported parameter"}})
	}))
	t.Cleanup(badReq.Close)
	err := h.app.Update(func(c *config.Config) error {
		c.Providers = append(c.Providers, config.Provider{ID: "nf", Name: "NF", Kind: "custom",
			BaseURL: notFound.URL + "/v1", OpenAIBaseURL: notFound.URL + "/v1", AuthStyle: "none",
			Enabled: true, AllowPrivate: true, SourceURL: "https://example.invalid", VerifiedAt: config.VerifiedAt},
			config.Provider{ID: "br", Name: "BR", Kind: "custom",
				BaseURL: badReq.URL + "/v1", OpenAIBaseURL: badReq.URL + "/v1", AuthStyle: "none",
				Enabled: true, AllowPrivate: true, SourceURL: "https://example.invalid", VerifiedAt: config.VerifiedAt})
		mk := func(id, prov string, q string) core.Model {
			return core.Model{ID: id, ProviderID: prov, UpstreamID: id, DisplayName: id,
				ContextWindow: 100000, MaxOutput: 4096, Capabilities: []string{core.CapText, core.CapTools},
				Quality: q, Speed: "fast", Enabled: true, SourceURL: "https://example.invalid",
				VerifiedAt: config.VerifiedAt, Price: core.Price{InputPerMTok: 1, OutputPerMTok: 1}}
		}
		c.Models = append(c.Models, mk("fake-carbon", "fake-openai", core.TierBest), mk("nf-model", "nf", core.TierEconomy), mk("br-model", "br", core.TierEconomy))
		c.Routing.Routes = []config.CustomRoute{{Name: "mix", Mode: "fallback",
			Models: []string{"fake-cheap", "fake-alt", "nf-model", "fake-carbon", "br-model"}}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ad, cookies, csrf := adminLogin(t, h, "pw-check-123")
	return &modelCheckFixture{h: h, url: ad.URL, cookies: cookies, csrf: csrf}
}

func modelByID(c *config.Config, id string) core.Model {
	m, _ := c.Model(id)
	return m
}

func routeModels(c *config.Config, name string) []string {
	for _, r := range c.Routing.Routes {
		if r.Name == name {
			return r.Models
		}
	}
	return nil
}

// Geçici hata (5xx) modeli kapatmaz ve yönlendirmeden çıkarmaz.
func TestModelCheckTransientErrorKeepsModelAndRoute(t *testing.T) {
	f := newModelCheckFixture(t)
	f.h.fake.mu.Lock()
	f.h.fake.failModel = "fake-alt"
	f.h.fake.mu.Unlock()
	f.runCheck(t)
	cfg := f.h.app.Config()
	if m := modelByID(cfg, "fake-alt"); !m.Enabled || m.AutoDisabled {
		t.Fatalf("model with a 500 was disabled: enabled=%v auto=%v", m.Enabled, m.AutoDisabled)
	}
	if got := routeModels(cfg, "mix"); !strings.Contains(strings.Join(got, ","), "fake-alt") {
		t.Fatalf("model dropped from route: %v", got)
	}
}

// Kesin ret (404) modeli yalnız kapatır; yönlendirmedeki sırası bozulmaz.
func TestModelCheckDefinitiveErrorDisablesAndRemovesFromRoute(t *testing.T) {
	f := newModelCheckFixture(t)
	f.runCheck(t)
	cfg := f.h.app.Config()
	if m := modelByID(cfg, "nf-model"); m.Enabled || !m.AutoDisabled {
		t.Fatalf("404 model should be auto-disabled: enabled=%v auto=%v", m.Enabled, m.AutoDisabled)
	}
	// Kesin ret alan model yönlendirmeden de çıkar; diğerlerinin sırası bozulmaz.
	want := "fake-cheap,fake-alt,fake-carbon,br-model"
	if got := strings.Join(routeModels(cfg, "mix"), ","); got != want {
		t.Fatalf("route: got %s want %s", got, want)
	}
	if m := modelByID(cfg, "fake-cheap"); !m.Enabled {
		t.Fatal("healthy model got disabled")
	}
	// 400 kesin ret sayılmaz: model açık kalır.
	if m := modelByID(cfg, "br-model"); !m.Enabled || m.AutoDisabled {
		t.Fatalf("model with a 400 was disabled: enabled=%v auto=%v", m.Enabled, m.AutoDisabled)
	}
}

// Kontrol, elle verilmiş kalite/hız etiketlerini ezmez.
func TestModelCheckKeepsQualityAndSpeed(t *testing.T) {
	f := newModelCheckFixture(t)
	if q, _ := config.ClassifyModel("fake-carbon fake-carbon"); q == core.TierBest {
		t.Skip("name heuristic already yields the same tier; test would prove nothing")
	}
	f.runCheck(t)
	cfg := f.h.app.Config()
	if m := modelByID(cfg, "fake-carbon"); m.Quality != core.TierBest {
		t.Fatalf("quality overwritten: %q", m.Quality)
	}
	if m := modelByID(cfg, "fake-cheap"); m.Speed != "fast" || m.Quality != core.TierEconomy {
		t.Fatalf("labels overwritten: quality=%q speed=%q", m.Quality, m.Speed)
	}
}

func createTestPerson(t *testing.T, h *harness) string {
	t.Helper()
	key, _, _ := secure.APIKey()
	p := store.Person{ID: "p_ban", Name: "Ban", Kind: "person", KeyPrefix: "x", RateLimitPerMin: 600}
	if err := h.st.CreatePerson(p, secure.HashToken(key)); err != nil {
		t.Fatal(err)
	}
	return key
}

// Yerel uygulamanın eski anahtarı, anahtarsız sahip isteğini ve geçerli
// anahtarı yasaklatmamalı.
func TestLoopbackBanDoesNotLockOutOwnerOrValidKey(t *testing.T) {
	h := newHarness(t, opts{})
	key := createTestPerson(t, h)
	var last *http.Response
	for i := 0; i < 5; i++ {
		last, _ = h.post(t, "/v1/chat/completions", openAIBody("auto", false), map[string]string{"Authorization": "Bearer sk-old-or-placeholder"})
	}
	if last.StatusCode != 401 && last.StatusCode != 429 {
		t.Fatalf("unexpected status for bad key: %d", last.StatusCode)
	}
	if resp, body := h.post(t, "/v1/chat/completions", openAIBody("auto", false), nil); resp.StatusCode != 200 {
		t.Fatalf("keyless owner request after bad keys: %d %s", resp.StatusCode, body)
	}
	if resp, body := h.post(t, "/v1/chat/completions", openAIBody("auto", false), map[string]string{"Authorization": "Bearer " + key}); resp.StatusCode != 200 {
		t.Fatalf("valid key after bad keys: %d %s", resp.StatusCode, body)
	}
	// Yasak yine de çalışır: kötü anahtar 429 almaya devam eder.
	if resp, _ := h.post(t, "/v1/chat/completions", openAIBody("auto", false), map[string]string{"Authorization": "Bearer sk-old-or-placeholder"}); resp.StatusCode != 429 {
		t.Fatalf("bad key should stay banned, got %d", resp.StatusCode)
	}
}

func postTo(t *testing.T, url string, headers map[string]string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest("POST", url+"/v1/chat/completions", strings.NewReader(string(openAIBody("auto", false))))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp
}

// Paylaşımlı dinleyicide kimlik başlıkları yok sayılır (her istekte farklı
// değer göndermek yasağı atlatamaz) ve yasak dinleyiciler arası geçmez.
func TestSharedListenerIgnoresIdentityHeadersAndBanIsPerListener(t *testing.T) {
	h := newHarness(t, opts{})
	shared := httptest.NewServer(proxy.New(h.app).APIHandler(true, "network"))
	t.Cleanup(shared.Close)
	var last *http.Response
	for i := 0; i < 6; i++ {
		last = postTo(t, shared.URL, map[string]string{
			"Authorization":        "Bearer wrong-key",
			"X-Tunnel-Identity":    fmt.Sprintf("rnd-%d", i),
			"Tailscale-User-Login": fmt.Sprintf("rnd-%d", i),
		})
	}
	if last.StatusCode != 429 {
		t.Fatalf("shared listener should ban despite rotating identity headers, got %d", last.StatusCode)
	}
	// Ağ dinleyicisindeki yasak loopback'te geçerli değil.
	if resp, _ := h.post(t, "/v1/chat/completions", openAIBody("auto", false), nil); resp.StatusCode != 200 {
		t.Fatalf("loopback affected by network ban: %d", resp.StatusCode)
	}
}

// İnternet dinleyicisinde yalnız yapılandırılmış sağlayıcının başlığı sayılır.
func TestInternetListenerTrustsOnlyConfiguredProviderHeader(t *testing.T) {
	h := newHarness(t, opts{})
	if err := h.app.Update(func(c *config.Config) error {
		c.Sharing.Tunnel.Provider = "custom"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	tun := httptest.NewServer(proxy.New(h.app).APIHandler(true, "internet"))
	t.Cleanup(tun.Close)
	// Sağlayıcıya ait olmayan başlık değiştirilerek yasak atlatılamaz.
	var last *http.Response
	for i := 0; i < 6; i++ {
		last = postTo(t, tun.URL, map[string]string{"Authorization": "Bearer wrong-key",
			"Tailscale-User-Login": fmt.Sprintf("rnd-%d", i)})
	}
	if last.StatusCode != 429 {
		t.Fatalf("foreign identity header bypassed the ban: %d", last.StatusCode)
	}
	// Yapılandırılmış başlık kimlik başına ayrı yasak anahtarı verir.
	if resp := postTo(t, tun.URL, map[string]string{"Authorization": "Bearer wrong-key", "X-Tunnel-Identity": "alice@example"}); resp.StatusCode != 401 {
		t.Fatalf("a different tunnel identity should not share the IP ban, got %d", resp.StatusCode)
	}
}

// Paylaşılan yasak anahtarı yasaklanmış olsa bile doğru imzalı, cihaza bağlı
// anahtar isteği 200 almalı.
func TestBanDoesNotBlockCorrectlySignedDeviceRequest(t *testing.T) {
	h := newHarness(t, opts{})
	priv, pub, err := connect.NewDevice()
	if err != nil {
		t.Fatal(err)
	}
	key, _, _ := secure.APIKey()
	person := store.Person{ID: "p_sigban", Name: "Signed", Kind: "person", KeyPrefix: "x", PublicKey: pub}
	if err := h.st.CreatePerson(person, secure.HashToken(key)); err != nil {
		t.Fatal(err)
	}
	if !h.app.Config().Connect.RequireSigned {
		t.Fatal("test expects Connect.RequireSigned to be on")
	}
	var last *http.Response
	for i := 0; i < 5; i++ {
		last, _ = h.post(t, "/v1/chat/completions", openAIBody("auto", false), map[string]string{"Authorization": "Bearer sk-stranger"})
	}
	if last.StatusCode != 401 && last.StatusCode != 429 {
		t.Fatalf("unexpected status for bad key: %d", last.StatusCode)
	}
	body := openAIBody("auto", false)
	_, sig, ts, nonce := devicesig.Sign(priv, "POST", "/v1/chat/completions", body)
	resp, b := h.post(t, "/v1/chat/completions", body, map[string]string{
		"Authorization":      "Bearer " + key,
		"X-Device-PublicKey": pub,
		"X-Device-Signature": sig,
		"X-Device-Timestamp": ts,
		"X-Device-Nonce":     nonce,
	})
	if resp.StatusCode != 200 {
		t.Fatalf("correctly signed request after ban: %d %s", resp.StatusCode, b)
	}
}

// Geçersiz anahtar (401) tüm kataloğu kapatmamalı; kullanıcının listeden çıkardığı modeller
// her kontrolde geri eklenmemeli.
func TestModelCheckProviderLevel401KeepsModelsAndDoesNotRefillRoutes(t *testing.T) {
	f := newModelCheckFixture(t)
	unauth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			writeJSON(w, 200, map[string]any{"object": "list", "data": []any{}})
			return
		}
		writeJSON(w, 401, map[string]any{"error": map[string]any{"message": "invalid api key"}})
	}))
	t.Cleanup(unauth.Close)
	err := f.h.app.Update(func(c *config.Config) error {
		c.Providers = append(c.Providers, config.Provider{ID: "au", Name: "AU", Kind: "custom",
			BaseURL: unauth.URL + "/v1", OpenAIBaseURL: unauth.URL + "/v1", AuthStyle: "none",
			Enabled: true, AllowPrivate: true, SourceURL: "https://example.invalid", VerifiedAt: config.VerifiedAt})
		for _, id := range []string{"au-1", "au-2"} {
			c.Models = append(c.Models, core.Model{ID: id, ProviderID: "au", UpstreamID: id, DisplayName: id,
				ContextWindow: 100000, MaxOutput: 4096, Capabilities: []string{core.CapText},
				Quality: core.TierEconomy, Speed: "fast", Enabled: true, SourceURL: "https://example.invalid",
				VerifiedAt: config.VerifiedAt})
		}
		// Kullanıcı "au-2"yi "mix" listesinden bilerek çıkarmış.
		for i := range c.Routing.Routes {
			if c.Routing.Routes[i].Name == "mix" {
				c.Routing.Routes[i].Models = append(c.Routing.Routes[i].Models, "au-1")
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	f.runCheck(t)
	cfg := f.h.app.Config()
	for _, id := range []string{"au-1", "au-2"} {
		if m := modelByID(cfg, id); !m.Enabled || m.AutoDisabled {
			t.Fatalf("%s: 401 sağlayıcı sorunudur, model kapatılmamalı (enabled=%v auto=%v)", id, m.Enabled, m.AutoDisabled)
		}
	}
	if !strings.Contains(strings.Join(routeModels(cfg, "mix"), ","), "au-1") {
		t.Fatal("au-1 yönlendirmeden çıkarılmamalı")
	}
	if strings.Contains(strings.Join(routeModels(cfg, "mix"), ","), "au-2") {
		t.Fatal("kullanıcının çıkardığı au-2 yeniden eklenmemeli")
	}
}

// Özel sağlayıcının adresi düzenlenince: önce düzenlenen adres sınanır (kaydetmeden),
// onaylanınca kaydedilir ve gerçekten kullanılan openai_base_url de yeni adrese taşınır.
func TestProviderEditedBaseURLTestsThenSaves(t *testing.T) {
	f := newModelCheckFixture(t)
	mkSrv := func() *httptest.Server {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/models") {
				writeJSON(w, 200, map[string]any{"object": "list", "data": []any{map[string]any{"id": "m1"}}})
				return
			}
			writeJSON(w, 200, map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": "pong"}}}})
		}))
		t.Cleanup(s.Close)
		return s
	}
	oldSrv, newSrv := mkSrv(), mkSrv()
	if err := f.h.app.Update(func(c *config.Config) error {
		c.Providers = append(c.Providers, config.Provider{ID: "ed", Name: "ED", Kind: "custom",
			BaseURL: oldSrv.URL + "/v1", OpenAIBaseURL: oldSrv.URL + "/v1", AuthStyle: "none",
			Enabled: true, AllowPrivate: true, SourceURL: "https://example.invalid", VerifiedAt: config.VerifiedAt})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	newBase := newSrv.URL + "/v1"
	// 1) Kaydetmeden önce yeni adresi test et.
	resp, b := adminDo(t, "POST", f.url+"/admin/api/providers/ed/test", mustJSON(map[string]any{"base_url": newBase, "allow_private": true}), f.cookies, f.csrf)
	if resp.StatusCode != 200 {
		t.Fatalf("test edited address: %d %s", resp.StatusCode, b)
	}
	if p, _ := f.h.app.Config().Provider("ed"); p.BaseURL != oldSrv.URL+"/v1" {
		t.Fatalf("test must not save the address: %s", p.BaseURL)
	}
	// 2) Onaylanan adres kaydedilir.
	cfg := f.h.app.Config()
	provs := append([]config.Provider(nil), cfg.Providers...) // canlı yapılandırmayı değiştirmemek için kopya
	for i := range provs {
		if provs[i].ID == "ed" {
			provs[i].BaseURL = newBase
		}
	}
	resp, b = adminDo(t, "PUT", f.url+"/admin/api/providers", mustJSON(map[string]any{"providers": provs}), f.cookies, f.csrf)
	if resp.StatusCode != 200 {
		t.Fatalf("save: %d %s", resp.StatusCode, b)
	}
	p, _ := f.h.app.Config().Provider("ed")
	if p.BaseURL != newBase || p.OpenAIBaseURL != newBase {
		t.Fatalf("address not applied: base=%s openai=%s", p.BaseURL, p.OpenAIBaseURL)
	}
	if got, _ := p.ResolveBase(core.FormatOpenAI); got != newBase {
		t.Fatalf("requests would still go to %s", got)
	}
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

func TestMasterKeyStableRevealableAndNewKeysRevealable(t *testing.T) {
	f := newModelCheckFixture(t)
	post := func(path string, body any) (int, map[string]any) {
		resp, b := adminDo(t, "POST", f.url+path, mustJSON(body), f.cookies, f.csrf)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		return resp.StatusCode, m
	}
	code, m1 := post("/admin/api/master-key", map[string]any{})
	if code != 200 || m1["api_key"] == "" {
		t.Fatalf("master: %d %v", code, m1)
	}
	_, m2 := post("/admin/api/master-key", map[string]any{})
	if m1["api_key"] != m2["api_key"] {
		t.Fatal("master key must be stable across calls")
	}
	// Anahtar gerçekten geçerli olmalı (özet kayıtlı).
	if _, ok, _ := f.h.app.Store.PersonByKeyHash(secure.HashToken(m1["api_key"].(string))); !ok {
		t.Fatal("master key hash not registered")
	}
	// Yeni anahtar göz işaretiyle görülebilir.
	code, c := post("/admin/api/people", map[string]any{"name": "x", "kind": "app", "rate_limit_per_min": 10, "max_concurrency": 1})
	if code != 200 {
		t.Fatalf("create: %d %v", code, c)
	}
	id := c["person"].(map[string]any)["id"].(string)
	_, rv := post("/admin/api/people/"+id+"/reveal-key", map[string]any{})
	if rv["api_key"] != c["api_key"] {
		t.Fatalf("reveal mismatch: %v vs %v", rv["api_key"], c["api_key"])
	}
	// Yenileme eskisini geçersiz kılar, yenisi görüntülenir.
	_, r := post("/admin/api/master-key/reset", map[string]any{})
	if r["api_key"] == m1["api_key"] {
		t.Fatal("reset must rotate the key")
	}
	if _, ok, _ := f.h.app.Store.PersonByKeyHash(secure.HashToken(m1["api_key"].(string))); ok {
		t.Fatal("old master key still valid")
	}
}
