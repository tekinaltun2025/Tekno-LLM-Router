package e2e

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
	"github.com/tekinaltun/llm-router/internal/router"
)

const noCredits = "You have insufficient credits to make this request. Please purchase more credits to continue using the service."

// addModel, var olan sahte sağlayıcıya ikinci bir model ekler.
func addModel(t *testing.T, h *harness, prov, name string, edit func(*core.Model)) string {
	t.Helper()
	id := prov + "/" + name
	if err := h.app.Update(func(c *config.Config) error {
		m, _ := c.Model(prov + "/m")
		m.ID, m.UpstreamID = id, name
		if edit != nil {
			edit(&m)
		}
		c.Models = append(c.Models, m)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

func parkedFor(h *harness, id string) time.Duration {
	_, until, _, _ := h.st.Health(id)
	if until.IsZero() {
		return 0
	}
	return time.Until(until)
}

func attemptClasses(t *testing.T, h *harness, resp *http.Response) string {
	t.Helper()
	_, atts := requestAttempts(t, h, resp)
	var out []string
	for _, a := range atts {
		if a.OK {
			out = append(out, "ok")
		} else {
			out = append(out, a.ErrorClass)
		}
	}
	return strings.Join(out, ",")
}

func TestAccountExhaustionParksProvider(t *testing.T) {
	for name, up := range map[string]*sfUp{
		"429": {status: 429, msg: noCredits},
		"402": {status: 402, msg: "Payment Required"},
		"400": {status: 400, msg: "Your credit balance is too low"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, opts{})
			ok := &sfUp{content: "tamam"}
			a, b := addSF(t, h, "pa", up), addSF(t, h, "pb", ok)
			a2 := addModel(t, h, "pa", "m2", nil)
			unpriced := addModel(t, h, "pa", "m3", func(m *core.Model) { m.Price = core.Price{} })
			free := addModel(t, h, "pa", "m:free", func(m *core.Model) { m.Price = core.Price{} })
			off := addModel(t, h, "pa", "off", func(m *core.Model) { m.Enabled = false })
			// Sahte adres 127.0.0.1 olduğundan yerel sayılmayan tek tür claudecode'dur; sınıfı billing belirler.
			if err := h.app.Update(func(c *config.Config) error {
				for i := range c.Providers {
					if c.Providers[i].ID == "pa" {
						c.Providers[i].Kind, c.Providers[i].Billing = "claudecode", "credit"
					}
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			setRoute(t, h, "fallback", a, a2, b)

			resp, body := h.post(t, "/v1/chat/completions", openAIBody("sf", false), nil)
			if resp.StatusCode != 200 || !strings.Contains(string(body), "tamam") {
				t.Fatalf("yanıt %d %s", resp.StatusCode, body)
			}
			if up.hits.Load() != 1 || ok.hits.Load() != 1 {
				t.Fatalf("vuruşlar pa=%d pb=%d", up.hits.Load(), ok.hits.Load())
			}
			if got := attemptClasses(t, h, resp); !strings.HasSuffix(got, ",parked,ok") {
				t.Fatalf("denemeler %s", got)
			}
			for _, id := range []string{a, a2, unpriced} {
				if d := parkedFor(h, id); d < 59*time.Minute || d > 61*time.Minute {
					t.Fatalf("%s beklemesi %v", id, d)
				}
			}
			if _, _, last, _ := h.st.Health(a2); !strings.HasPrefix(last, "balance: ") {
				t.Fatalf("last_error %q", last)
			}
			if parkedFor(h, free) != 0 || parkedFor(h, off) != 0 || parkedFor(h, b) != 0 {
				t.Fatal("başka sınıftaki/kapalı/başka sağlayıcı modeli bekletildi")
			}
			d, err := h.app.Engine.Decide(router.Input{NoPersist: true, Parsed: &core.ChatRequest{Format: core.FormatOpenAI, Model: "sf"}})
			if err != nil || len(d.Candidates) != 1 || d.ModelID != b {
				t.Fatalf("sonraki karar %+v %v", d, err)
			}
		})
	}
}

func TestExhaustionParkTimes(t *testing.T) {
	h := newHarness(t, opts{})
	reset := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Second)
	ok := addSF(t, h, "ok", &sfUp{content: "x"})
	a := addSF(t, h, "plan", &sfUp{status: 429, msg: "Your token-plan 1-month quota has been exhausted. The quota will reset at " + reset.Format("01-02 15:04:05") + " UTC."})
	g := addSF(t, h, "goog", &sfUp{streamErr: "You exceeded your current quota, please check your plan and billing details. Please retry in 34.2s"})
	g2 := addModel(t, h, "goog", "m2", nil)
	// Yüzlerce eski hata kaydırmayı taşırmamalı: bekleme 6 saatle sınırlı.
	old := addSF(t, h, "old", &sfUp{status: 429, msg: "quota exceeded"})
	rate := addSF(t, h, "rate", &sfUp{status: 429, msg: "slow down"})
	h.st.SetHealth(rate, 337, time.Time{}, "")
	perMin := addSF(t, h, "permin", &sfUp{status: 429, msg: "Rate limit exceeded: free-models-per-min."})
	perMin2 := addModel(t, h, "permin", "m2", nil)
	down := addSF(t, h, "down", &sfUp{status: 500, msg: "boom"})
	h.st.SetHealth(down, 337, time.Time{}, "")
	h.st.SetHealth(old, 337, time.Time{}, "")
	setRoute(t, h, "fallback", a, g, old, rate, perMin, down, ok)
	if resp, body := h.post(t, "/v1/chat/completions", openAIBody("sf", true), nil); resp.StatusCode != 200 {
		t.Fatalf("yanıt %d %s", resp.StatusCode, body)
	}
	if _, until, _, _ := h.st.Health(a); !until.Equal(reset) {
		t.Fatalf("sıfırlanma %v, beklenen %v", until, reset)
	}
	if d := parkedFor(h, g); d < 50*time.Second || d > 61*time.Second {
		t.Fatalf("kısa bekleme %v", d)
	}
	if parkedFor(h, g2) != 0 {
		t.Fatal("modele özel kota bütün sağlayıcıyı bekletti")
	}
	if d := parkedFor(h, old); d < 5*time.Hour || d > 6*time.Hour {
		t.Fatalf("üst sınır %v", d)
	}
	for _, id := range []string{rate, down} {
		if d := parkedFor(h, id); d < 14*time.Minute || d > 15*time.Minute {
			t.Fatalf("%s üst sınırı %v", id, d)
		}
	}
	for _, id := range []string{perMin, perMin2} {
		if d := parkedFor(h, id); d < 50*time.Second || d > time.Minute {
			t.Fatalf("%s dakikalık sınır beklemesi %v", id, d)
		}
	}
}

// Bekleyen modele gelen yeni hatalar beklemeyi ne katlar ne kısaltır; yalnız
// sağlayıcının açıkça bildirdiği daha geç zaman uzatır.
func TestParkIsStableWhileParked(t *testing.T) {
	h := newHarness(t, opts{})
	up := &sfUp{status: 429, msg: noCredits}
	id := addSF(t, h, "pa", up)
	hit := func() (int, time.Time) {
		h.post(t, "/v1/chat/completions", openAIBody(id, false), nil)
		n, until, _, _ := h.st.Health(id)
		return n, until
	}
	n1, u1 := hit()
	if n2, u2 := hit(); n2 != n1 || !u2.Equal(u1) {
		t.Fatalf("bekleme değişti: %d %v → %d %v", n1, u1, n2, u2)
	}
	up.status, up.msg = 500, "boom"
	if _, u := hit(); !u.Equal(u1) {
		t.Fatalf("sıradan arıza beklemeyi değiştirdi: %v → %v", u1, u)
	}
	reset := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Second)
	up.status, up.msg = 429, "quota resets at "+reset.Format(time.DateTime)
	if _, u := hit(); !u.Equal(reset) {
		t.Fatalf("açık sıfırlanma zamanı uygulanmadı: %v", u)
	}
}

func TestBalancedStickyRebindsAfterFailover(t *testing.T) {
	for _, stream := range []bool{false, true} {
		h := newHarness(t, opts{})
		ua, ub := &sfUp{content: "a"}, &sfUp{content: "b"}
		a, b := addSF(t, h, "pa", ua), addSF(t, h, "pb", ub)
		setRoute(t, h, "balanced", a, b)
		serve := func(want string) {
			t.Helper()
			resp, body := h.post(t, "/v1/chat/completions", openAIBody("sf", stream), nil)
			if resp.StatusCode != 200 {
				t.Fatalf("yanıt %d %s", resp.StatusCode, body)
			}
			if rec, _ := requestAttempts(t, h, resp); rec.Model != want {
				t.Fatalf("stream=%v: %s yanıtladı, beklenen %s", stream, rec.Model, want)
			}
		}
		serve(a)
		serve(a) // aynı konuşma aynı modelde kalır
		ua.status, ua.msg = 429, noCredits
		serve(b)
		if err := h.st.ClearHealth(""); err != nil {
			t.Fatal(err)
		}
		ua.status = 0
		hits := ua.hits.Load()
		serve(b)
		if ua.hits.Load() != hits {
			t.Fatal("oturum yedeğe bağlanmadı")
		}
	}
}

// Sınırı olmayan sağlayıcının günlük sayacı gerçek kullanımı göstermeli; dengeli sıra buna bakar.
func TestUnlimitedProviderTokensCounted(t *testing.T) {
	h := newHarness(t, opts{})
	id := addSF(t, h, "pa", &sfUp{content: "a"})
	for _, stream := range []bool{false, true} {
		if resp, body := h.post(t, "/v1/chat/completions", openAIBody(id, stream), nil); resp.StatusCode != 200 {
			t.Fatalf("yanıt %d %s", resp.StatusCode, body)
		}
	}
	n, err := h.st.Quota("provider:pa", "tokens_day", time.Now().UTC().Format("2006-01-02"))
	if err != nil || n != 30 {
		t.Fatalf("tokens_day %d %v, beklenen 30", n, err)
	}
}

func TestExplicitFallbackServesFromRoute(t *testing.T) {
	h := newHarness(t, opts{})
	bad := &sfUp{status: 429, msg: noCredits}
	a, b := addSF(t, h, "pa", bad), addSF(t, h, "pb", &sfUp{content: "b"})
	setRoute(t, h, "fallback", b)
	if err := h.app.Update(func(c *config.Config) error { c.Routing.ExplicitFallbackRoute = "sf"; return nil }); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if resp, body := h.post(t, "/v1/chat/completions", openAIBody(a, false), nil); resp.StatusCode != 200 {
			t.Fatalf("yanıt %d %s", resp.StatusCode, body)
		}
	}
	if bad.hits.Load() != 1 {
		t.Fatalf("tükenen sağlayıcıya %d istek gitti", bad.hits.Load())
	}
}

func TestSessionHeaderReachesUpstream(t *testing.T) {
	h := newHarness(t, opts{})
	var mu sync.Mutex
	var got string
	ok := &sfUp{content: "x"}
	id := addSF(t, h, "pa", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = r.Header.Get("X-Conv")
		mu.Unlock()
		ok.ServeHTTP(w, r)
	}))
	if err := h.app.Update(func(c *config.Config) error {
		for i := range c.Providers {
			if c.Providers[i].ID == "pa" {
				c.Providers[i].SessionHeader = "X-Conv"
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	send := func(headers map[string]string) string {
		h.post(t, "/v1/chat/completions", openAIBody(id, false), headers)
		mu.Lock()
		defer mu.Unlock()
		return got
	}
	if v := send(map[string]string{"X-Session-Id": "s-1"}); v != "s-1" {
		t.Fatalf("başlık %q", v)
	}
	if v := send(nil); !strings.HasPrefix(v, "auto-") {
		t.Fatalf("başlık %q", v)
	}
}

func TestQuotaAwarenessAdminAPI(t *testing.T) {
	h := newHarness(t, opts{})
	a := addSF(t, h, "pa", &sfUp{content: "a"})
	ad, cookies, csrf := adminLogin(t, h, "correct horse battery")
	do := func(method, path string, body any) (int, []byte) {
		t.Helper()
		var b []byte
		if body != nil {
			b, _ = json.Marshal(body)
		}
		resp, out := adminDo(t, method, ad.URL+path, b, cookies, csrf)
		return resp.StatusCode, out
	}

	setRoute(t, h, "fallback", a)
	rt := h.app.Config().Clone().Routing
	rt.Routes = []config.CustomRoute{{Name: "sf", Mode: "balanced", Models: []string{a}}}
	rt.ExplicitFallbackRoute, rt.BackgroundRoute = "sf", "sf"
	if code, out := do("PUT", "/admin/api/routing", rt); code != 200 {
		t.Fatalf("PUT routing %d %s", code, out)
	}
	_, out := do("GET", "/admin/api/routing", nil)
	var gr struct {
		Routing map[string]json.RawMessage `json:"routing"`
	}
	_ = json.Unmarshal(out, &gr)
	t.Logf("GET routing: routes=%s explicit_fallback_route=%s background_route=%s", gr.Routing["routes"], gr.Routing["explicit_fallback_route"], gr.Routing["background_route"])
	if string(gr.Routing["explicit_fallback_route"]) != `"sf"` || string(gr.Routing["background_route"]) != `"sf"` ||
		!strings.Contains(string(gr.Routing["routes"]), `"mode":"balanced"`) {
		t.Fatalf("GET routing %s", out)
	}
	for _, edit := range []func(*config.Routing){
		func(r *config.Routing) { r.ExplicitFallbackRoute = "yok" },
		func(r *config.Routing) { r.BackgroundRoute = "yok" },
	} {
		bad := rt
		edit(&bad)
		if code, _ := do("PUT", "/admin/api/routing", bad); code != 400 {
			t.Fatalf("olmayan yönlendirme adı kabul edildi: %d", code)
		}
	}

	provs := h.app.Config().Clone().Providers
	set := func(v string) (int, []byte) {
		for i := range provs {
			if provs[i].ID == "pa" {
				provs[i].SessionHeader = v
			}
		}
		return do("PUT", "/admin/api/providers", map[string]any{"providers": provs})
	}
	for _, v := range []string{"Authorization", "x-api-key", "HOST", "X Bad", "X:Bad", "X-ş"} {
		if code, _ := set(v); code != 400 {
			t.Fatalf("%q kabul edildi: %d", v, code)
		}
	}
	if code, out := set("X-Conv"); code != 200 {
		t.Fatalf("PUT providers %d %s", code, out)
	}
	if _, out = do("GET", "/admin/api/providers", nil); !strings.Contains(string(out), `"session_header":"X-Conv"`) {
		t.Fatalf("GET providers %s", out)
	}
	for i := range provs {
		if provs[i].ID == "pa" {
			provs[i].Billing = "credit"
		}
	}
	if code, out := set("X-Conv"); code != 200 {
		t.Fatalf("PUT billing %d %s", code, out)
	}
	if _, out = do("GET", "/admin/api/providers", nil); !strings.Contains(string(out), `"session_header":"X-Conv","billing":"credit"`) {
		t.Fatalf("GET providers %s", out)
	}
	for i := range provs {
		provs[i].Billing = "abc"
	}
	if code, _ := set("X-Conv"); code != 400 {
		t.Fatalf("billing abc kabul edildi: %d", code)
	}
	disk, _, err := config.Load(h.app.CfgPath, false)
	if err != nil || disk.Routing.Routes[0].Mode != "balanced" || disk.Routing.ExplicitFallbackRoute != "sf" {
		t.Fatalf("diskten okunan %+v %v", disk, err)
	}

	until := time.Now().Add(time.Hour)
	h.st.SetHealth("m1", 3, until, "x")
	h.st.SetHealth("m2", 3, until, "x")
	if resp, _ := adminDo(t, "DELETE", ad.URL+"/admin/api/health", nil, cookies, ""); resp.StatusCode == 200 {
		t.Fatal("CSRF'siz silme kabul edildi")
	}
	if code, out := do("DELETE", "/admin/api/health?model=m1", nil); code != 200 || strings.TrimSpace(string(out)) != `{"ok":true}` {
		t.Fatalf("DELETE %d %s", code, out)
	}
	if parkedFor(h, "m1") != 0 || parkedFor(h, "m2") == 0 {
		t.Fatal("yalnız m1 silinmeliydi")
	}
	do("DELETE", "/admin/api/health", nil)
	if parkedFor(h, "m2") != 0 {
		t.Fatal("hepsi silinmeliydi")
	}
}

// Sıradan arıza beklemesi (60 sn), arkasından gelen tükenmenin beklemesini engellemez.
func TestExhaustionReplacesOrdinaryCooldown(t *testing.T) {
	h := newHarness(t, opts{})
	up, up2 := &sfUp{status: 500, msg: "boom"}, &sfUp{status: 500, msg: "boom"}
	a := addSF(t, h, "pa", up)
	b := addModel(t, h, "pa", "m2", nil)
	c := addSF(t, h, "pb", up2)
	hit := func(id string) { h.post(t, "/v1/chat/completions", openAIBody(id, false), nil) }
	for range 3 {
		hit(a)
		hit(c)
	}
	if d := parkedFor(h, a); d <= 0 || d > time.Minute {
		t.Fatalf("sıradan bekleme %v", d)
	}
	up.status, up.msg = 402, "payment required"
	hit(b)
	for _, id := range []string{a, b} {
		_, _, last, _ := h.st.Health(id)
		if d := parkedFor(h, id); d < 59*time.Minute || !strings.HasPrefix(last, "balance: ") {
			t.Fatalf("%s bekleme %v, hata %q", id, d, last)
		}
	}
	up2.status, up2.msg = 429, "retry in 2h"
	hit(c)
	if d := parkedFor(h, c); d < 119*time.Minute || d > 2*time.Hour {
		t.Fatalf("bekleme %v", d)
	}
	// Tükenme beklemesindeyken gelen 500 kaydın nedenini silmez; sonraki 429 süreyi katlamaz.
	_, before, _, _ := h.st.Health(c)
	up2.status, up2.msg = 500, "boom"
	hit(c)
	up2.status, up2.msg = 429, "retry in 5h"
	hit(c)
	if _, after, last, _ := h.st.Health(c); !after.Equal(before) || !strings.HasPrefix(last, "rate: ") {
		t.Fatalf("bekleme %v → %v, hata %q", before, after, last)
	}
}

// Akış istenmişken 200 ile gelen düz JSON hata gövdesi de tükenme sayılır.
func TestStreamJSONErrorBodyParks(t *testing.T) {
	h := newHarness(t, opts{})
	jsonErr := func(ct string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", ct)
			_, _ = w.Write([]byte("{\n \"error\": {\"message\": \"" + noCredits + "\"}\n}"))
		})
	}
	a := addSF(t, h, "pa", jsonErr("application/json"))
	b := addSF(t, h, "pb", jsonErr("text/plain"))
	direct := addSF(t, h, "pd", jsonErr("application/json; charset=utf-8"))
	ok := addSF(t, h, "ok", &sfUp{content: "tamam"})
	setRoute(t, h, "fallback", a, b, ok)
	if resp, body := h.post(t, "/v1/chat/completions", openAIBody("sf", true), nil); resp.StatusCode != 200 || !strings.Contains(string(body), "tamam") {
		t.Fatalf("yanıt %d %s", resp.StatusCode, body)
	}
	if resp, body := h.post(t, "/v1/chat/completions", openAIBody(direct, true), nil); resp.StatusCode == 200 {
		t.Fatalf("hata gövdesi başarı sayıldı: %s", body)
	}
	for _, id := range []string{a, b, direct} {
		if d := parkedFor(h, id); d < 59*time.Minute || d > time.Hour {
			t.Fatalf("%s bekleme %v", id, d)
		}
	}
}

func TestRouteReferencesOnWritePaths(t *testing.T) {
	h := newHarness(t, opts{})
	a := addSF(t, h, "pa", &sfUp{content: "a"})
	setRoute(t, h, "fallback", a)
	ad, cookies, csrf := adminLogin(t, h, "correct horse battery")
	do := func(method, path string, body any) int {
		t.Helper()
		b, _ := json.Marshal(body)
		resp, out := adminDo(t, method, ad.URL+path, b, cookies, csrf)
		if resp.StatusCode != 200 {
			t.Logf("%s %s → %d %s", method, path, resp.StatusCode, out)
		}
		return resp.StatusCode
	}
	refs := func() [2]string {
		r := h.app.Config().Routing
		return [2]string{r.ExplicitFallbackRoute, r.BackgroundRoute}
	}
	setRefs := func(explicit, background string) {
		t.Helper()
		if err := h.app.Update(func(c *config.Config) error {
			c.Routing.ExplicitFallbackRoute, c.Routing.BackgroundRoute = explicit, background
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	imp := func(mode string, edit func(*config.Config)) int {
		t.Helper()
		c := h.app.Config().Clone()
		edit(c)
		return do("POST", "/admin/api/config/import", map[string]any{"mode": mode,
			"payload": map[string]any{"format": "tekno-llm-router-backup", "version": 2, "config": c}})
	}

	// Kopuk başvuru PUT config ve replace ile yazılamaz.
	bad := h.app.Config().Clone()
	bad.Routing.BackgroundRoute = "yok"
	if code := do("PUT", "/admin/api/config", bad); code != 400 {
		t.Fatalf("PUT config %d", code)
	}
	if code := imp("replace", func(c *config.Config) { c.Routing.ExplicitFallbackRoute = "yok" }); code != 400 {
		t.Fatalf("replace %d", code)
	}

	// merge: boş alan dolar (ad dosyada ya da mevcut yapılandırmada olabilir), kopuk ad alınmaz.
	merge := func(explicit, background string) {
		t.Helper()
		if code := imp("merge", func(c *config.Config) {
			c.Routing.Routes = []config.CustomRoute{{Name: "yeni", Models: []string{a}}}
			c.Routing.ExplicitFallbackRoute, c.Routing.BackgroundRoute = explicit, background
		}); code != 200 {
			t.Fatalf("merge %d", code)
		}
	}
	merge("sf", "yok")
	if got := refs(); got != [2]string{"sf", ""} {
		t.Fatalf("merge sonrası %v", got)
	}
	merge("yeni", "yeni") // dolu değer ezilmez
	if got := refs(); got != [2]string{"sf", "yeni"} {
		t.Fatalf("merge sonrası %v", got)
	}

	// rules/import: dosyada olmayan alan, yönlendirmesi duruyorsa korunur.
	rules := func(names []string, extra map[string]any) int {
		t.Helper()
		rt := h.app.Config().Clone().Routing
		rt.ExplicitFallbackRoute, rt.BackgroundRoute, rt.Routes = "", "", nil
		for _, n := range names {
			rt.Routes = append(rt.Routes, config.CustomRoute{Name: n, Models: []string{a}})
		}
		b, _ := json.Marshal(rt)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		for k, v := range extra {
			m[k] = v
		}
		return do("POST", "/admin/api/rules/import", map[string]any{"routing": m})
	}
	if code := rules([]string{"sf"}, nil); code != 200 || refs() != [2]string{"sf", ""} {
		t.Fatalf("rules import %d %v", code, refs())
	}
	if code := rules([]string{"sf"}, map[string]any{"background_route": "yok"}); code != 400 {
		t.Fatalf("rules import kopuk ad %d", code)
	}
	setRefs("sf", "sf")
	if code := rules([]string{"sf"}, map[string]any{"background_route": ""}); code != 200 || refs() != [2]string{"sf", ""} {
		t.Fatalf("açıkça boşaltılan alan %d %v", code, refs())
	}
}
