package e2e

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
)

// 4.5.0 "kota farkındalığı": CLI ve TUI yüzeyleri, gerçek yönetim sunucusuna karşı.

// Sunucu kimliği yukarı kimlikten türetir; "/" içerir.
const slashModel = "fake-openai/m-x"

// yalnız sağlık kaydında olan, URL'de kaçışlanması gereken bir kimlik
const oddModel = "org/m&x y"

func quotaFix(t *testing.T) *cliFix {
	t.Helper()
	f := newCLIFix(t, true)
	if err := f.h.app.Update(func(c *config.Config) error {
		for _, m := range c.Models {
			if m.ID == "fake-cheap" {
				m.ID, m.UpstreamID = slashModel, "m-x"
				c.Models = append(c.Models, m)
				break
			}
		}
		c.Routing.Routes = []config.CustomRoute{
			{Name: "Ana Yol", Mode: "balanced", Models: []string{"fake-cheap"}},
			{Name: "arka", Models: []string{"fake-alt"}},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return f
}

func provCfg(f *cliFix, id string) config.Provider {
	for _, p := range f.h.app.Config().Providers {
		if p.ID == id {
			return p
		}
	}
	f.t.Fatalf("no provider %s", id)
	return config.Provider{}
}

func routeMode(f *cliFix, name string) string {
	r, _ := f.h.app.Config().CustomRoute(name)
	return r.Mode
}

func wantRefs(t *testing.T, f *cliFix, explicit, background string) {
	t.Helper()
	r := f.h.app.Config().Routing
	if r.ExplicitFallbackRoute != explicit || r.BackgroundRoute != background {
		t.Fatalf("refs = %q, %q; want %q, %q", r.ExplicitFallbackRoute, r.BackgroundRoute, explicit, background)
	}
}

func TestCLIProviderBillingAndSessionHeader(t *testing.T) {
	f := quotaFix(t)
	contains(t, f.ok("providers", "billing", "fake-openai", "subscription"), "fake-openai", "subscription")
	if p := provCfg(f, "fake-openai"); p.Billing != "subscription" || !p.Subscription {
		t.Fatalf("billing not stored: %+v", p)
	}
	f.ok("providers", "session-header", "fake-openai", "CommandCode-Session-Id")
	// başka komutların kaydı iki alanı da korur
	f.ok("providers", "disable", "fake-openai")
	f.ok("providers", "enable", "fake-openai")
	f.ok("providers", "billing", "fake-anthropic", "credit")
	if p := provCfg(f, "fake-openai"); p.Billing != "subscription" || p.SessionHeader != "CommandCode-Session-Id" {
		t.Fatalf("fields lost: %+v", p)
	}
	contains(t, f.ok("providers", "list"), "paid subscription", "Credit", "SESSION HEADER", "CommandCode-Session-Id")
	contains(t, f.ok("providers", "list", "--json"), `"billing"`, `"session_header"`)
	// eski abonelik anahtarı açık ücret türüyle çelişmez
	f.ok("providers", "subscription", "fake-openai", "off")
	if p := provCfg(f, "fake-openai"); p.Billing != "" || p.Subscription {
		t.Fatalf("subscription off: %+v", p)
	}
	f.ok("providers", "subscription", "fake-anthropic", "on")
	if p := provCfg(f, "fake-anthropic"); p.Billing != "subscription" {
		t.Fatalf("subscription on: %+v", p)
	}
	f.ok("providers", "billing", "fake-anthropic", "auto")
	f.ok("providers", "session-header", "fake-openai", "none")
	if p := provCfg(f, "fake-openai"); p.SessionHeader != "" {
		t.Fatalf("header not cleared: %+v", p)
	}
	if p := provCfg(f, "fake-anthropic"); p.Billing != "" || p.Subscription {
		t.Fatalf("auto: %+v", p)
	}

	puts := f.hitCount("PUT /admin/api/providers")
	f.expectCode(1, "providers", "billing", "nope", "free")
	f.expectCode(1, "providers", "session-header", "nope", "X-Id")
	f.expectCode(2, "providers", "billing", "fake-openai", "gratis")
	f.expectCode(2, "providers", "billing", "fake-openai")
	f.expectCode(2, "providers", "session-header", "fake-openai")
	if f.hitCount("PUT /admin/api/providers") != puts {
		t.Fatal("failed commands must not save")
	}
	f.expectCode(1, "providers", "session-header", "fake-openai", "bad header") // sunucu 400
}

func TestCLIRoutesModeAndRefs(t *testing.T) {
	f := quotaFix(t)
	f.ok("routes", "fallback", "ana", "yol") // büyük/küçük harf duyarsız, kayıtlı ad yazılır
	f.ok("routes", "background", "arka")
	wantRefs(t, f, "Ana Yol", "arka")
	contains(t, f.ok("routes", "list"), "fallback route: Ana Yol", "Background route: arka", "balanced")
	// mod değişikliği başvuruları korur
	f.ok("routes", "mode", "Ana Yol", "random")
	f.ok("routes", "mode", "Ana", "Yol", "balanced")
	f.ok("routes", "mode", "arka", "balanced")
	wantRefs(t, f, "Ana Yol", "arka")
	if routeMode(f, "Ana Yol") != "balanced" || routeMode(f, "arka") != "balanced" {
		t.Fatalf("modes: %+v", f.h.app.Config().Routing.Routes)
	}
	f.ok("routes", "fallback", "none")
	wantRefs(t, f, "", "arka")
	if m := f.json("routes", "background", "none"); m["background_route"] != "" {
		t.Fatalf("json: %v", m)
	}
	wantRefs(t, f, "", "")

	puts := f.hitCount("PUT /admin/api/routing")
	_, errb := f.expectCode(1, "routes", "fallback", "yok-boyle")
	contains(t, errb, "no such route: yok-boyle")
	f.expectCode(1, "routes", "background", "yok-boyle")
	f.expectCode(1, "routes", "mode", "yok-boyle", "balanced")
	f.expectCode(2, "routes", "mode", "arka", "weighted")
	f.expectCode(2, "routes", "mode", "arka")
	f.expectCode(2, "routes", "fallback")
	if f.hitCount("PUT /admin/api/routing") != puts {
		t.Fatal("failed commands must not save")
	}
}

func TestCLIParkedRejectsExtraArgs(t *testing.T) {
	f := quotaFix(t)
	f.expectCode(2, "status", "parked", "junk")
	f.expectCode(2, "status", "parked", "junk", "--json")
}

func setRoutes(t *testing.T, f *cliFix, names ...string) {
	t.Helper()
	if err := f.h.app.Update(func(c *config.Config) error {
		c.Routing.Routes = nil
		for _, n := range names {
			c.Routing.Routes = append(c.Routing.Routes, config.CustomRoute{Name: n, Models: []string{"fake-cheap"}})
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestCLIRouteNameTurkishFold(t *testing.T) {
	f := quotaFix(t)
	setRoutes(t, f, "Özet İşleri", "Işık", "Kod", "kod")
	f.ok("routes", "fallback", "özet işleri")
	f.ok("routes", "background", "ışık")
	wantRefs(t, f, "Özet İşleri", "Işık")
	f.ok("routes", "mode", "ÖZET IŞLERI", "random")
	if routeMode(f, "Özet İşleri") != "random" {
		t.Fatalf("modes: %+v", f.h.app.Config().Routing.Routes)
	}
	contains(t, f.ok("routes", "show", "özet", "işleri"), "Özet İşleri")
	f.ok("routes", "background", "kod") // tam eşleşme önce gelir
	wantRefs(t, f, "Özet İşleri", "kod")

	puts := f.hitCount("PUT /admin/api/routing")
	for _, args := range [][]string{{"routes", "fallback", "KOD"}, {"routes", "background", "KOD"},
		{"routes", "mode", "KOD", "random"}, {"routes", "show", "KOD"}} {
		_, errb := f.expectCode(1, args...)
		contains(t, errb, "more than one route", "Kod, kod")
	}
	if f.hitCount("PUT /admin/api/routing") != puts {
		t.Fatal("ambiguous name must not save")
	}
}

func TestCLIRouteNamedNone(t *testing.T) {
	f := quotaFix(t)
	// yönlendirme yokken "none" ve --clear temizler
	f.ok("routes", "fallback", "arka")
	f.ok("routes", "fallback", "--clear")
	wantRefs(t, f, "", "")

	setRoutes(t, f, "none", "arka")
	f.ok("routes", "fallback", "arka")
	f.ok("routes", "background", "arka")
	puts := f.hitCount("PUT /admin/api/routing")
	for _, sub := range []string{"fallback", "background"} {
		_, errb := f.expectCode(2, "routes", sub, "none")
		contains(t, errb, "--clear", "rename")
		f.expectCode(2, "routes", sub, "arka", "--clear")
	}
	if f.hitCount("PUT /admin/api/routing") != puts {
		t.Fatal("refused commands must not save")
	}
	wantRefs(t, f, "arka", "arka")
	f.ok("routes", "fallback", "--clear")
	f.ok("routes", "background", "--clear")
	wantRefs(t, f, "", "")
}

func TestCLIParkedAndUnpark(t *testing.T) {
	f := quotaFix(t)
	later := time.Now().Add(time.Hour)
	f.h.st.SetHealth(oddModel, 1, later, "quota: daily limit")
	f.h.st.SetHealth("fake-cheap", 1, later, "balance: empty")
	f.h.st.SetHealth("fake-alt", 1, later, "rate: slow down")
	f.h.st.SetHealth("fake-anthropic-model", 1, time.Now().Add(-time.Hour), "quota: old")
	out := f.ok("status", "parked")
	contains(t, out, oddModel, "Quota used up", "Out of credit", "Rate limit")
	if strings.Contains(out, "fake-anthropic-model") {
		t.Fatalf("expired park listed:\n%s", out)
	}
	if rows := f.json("status", "parked")["parked"].([]any); len(rows) != 3 {
		t.Fatalf("parked json: %v", rows)
	}

	var queries []string
	f.hook = func(w http.ResponseWriter, r *http.Request, _ []byte) bool {
		if r.Method == "DELETE" && r.URL.Path == "/admin/api/health" {
			queries = append(queries, r.URL.RawQuery)
		}
		return false
	}
	_, errb := f.expectCode(1, "status", "unpark", "nope")
	contains(t, errb, "no such model: nope")
	f.expectCode(2, "status", "unpark", "")
	f.expectCode(2, "status", "unpark")
	f.expectCode(2, "status", "unpark", "all") // terminal yok, --yes yok
	f.expectCode(2, "status", "bogus")
	if len(queries) != 0 {
		t.Fatalf("unexpected DELETE: %v", queries)
	}
	f.ok("status", "unpark", oddModel)
	if len(queries) != 1 || queries[0] != "model=org%2Fm%26x+y" {
		t.Fatalf("query: %v", queries)
	}
	if rows := f.json("status", "parked")["parked"].([]any); len(rows) != 2 {
		t.Fatalf("after unpark: %v", rows)
	}
	f.ok("status", "unpark", "all", "--yes")
	if rows := f.json("status", "parked")["parked"].([]any); len(rows) != 0 {
		t.Fatalf("after unpark all: %v", rows)
	}
	contains(t, f.ok("status", "parked"), "No parked models.")
}

func TestTUIRoutingModeAndRefs(t *testing.T) {
	f := quotaFix(t)
	d, _ := newTUIDriver(t, f, 120, 35)
	d.Press("4")
	waitText(t, d, "routing", "Ana Yol", "Balanced (free", "Explicit-model fallback: -")

	d.Press("f")
	waitText(t, d, "picker", "Enter select", "none")
	d.Type("Ana")
	d.Press("enter")
	waitText(t, d, "explicit saved", "Explicit-model fallback: Ana Yol")
	d.Press("b")
	d.Type("arka")
	d.Press("enter")
	waitText(t, d, "background saved", "Background: arka")
	wantRefs(t, f, "Ana Yol", "arka")
	before := f.hitCount("PUT /admin/api/routing/default-tier")
	d.Press("t")
	if !d.Wait(func(string) bool { return f.hitCount("PUT /admin/api/routing/default-tier") == before+1 }, 5*time.Second) {
		t.Fatalf("default tier not saved:\n%s", d.Text())
	}
	wantRefs(t, f, "Ana Yol", "arka")

	// başka bir kayıt başvuruları ve balanced modunu korur
	d.Press("home", "down", "o") // arka: fallback -> round_robin
	d.Press("s")
	waitText(t, d, "saved", "Routing saved")
	wantRefs(t, f, "Ana Yol", "arka")
	if routeMode(f, "Ana Yol") != "balanced" || routeMode(f, "arka") != "round_robin" {
		t.Fatalf("modes: %+v", f.h.app.Config().Routing.Routes)
	}

	// yeniden adlandırılan başvuru taşınır, silinen boşalır
	d.Press("e")
	for i := 0; i < 4; i++ {
		d.Press("backspace")
	}
	d.Type("yeni")
	d.Press("enter")
	waitText(t, d, "renamed draft", "Background: yeni")
	d.Press("f")
	waitText(t, d, "picker blocked while dirty", "unsaved routing changes")
	d.Press("home", "d", "y")
	waitText(t, d, "deleted draft", "Explicit-model fallback: -")
	d.Press("s")
	ok := d.Wait(func(string) bool {
		r := f.h.app.Config().Routing
		return r.ExplicitFallbackRoute == "" && r.BackgroundRoute == "yeni" && len(r.Routes) == 1
	}, 5*time.Second)
	if !ok {
		t.Fatalf("not saved: %+v\n%s", f.h.app.Config().Routing, d.Text())
	}
}

func TestTUIProviderBillingHeaderAndUnpark(t *testing.T) {
	f := quotaFix(t)
	later := time.Now().Add(time.Hour)
	f.h.st.SetHealth(slashModel, 1, later, "quota: daily limit")
	f.h.st.SetHealth("fake-alt", 1, later, "rate: slow down")
	var queries []string
	f.hook = func(w http.ResponseWriter, r *http.Request, _ []byte) bool {
		if r.Method == "DELETE" && r.URL.Path == "/admin/api/health" {
			queries = append(queries, r.URL.RawQuery)
		}
		return false
	}
	d, c := newTUIDriver(t, f, 120, 35)
	d.Press("3")
	waitText(t, d, "providers", "Fake OpenAI", "Claude Code")
	d.Press("down", "down")
	waitText(t, d, "parked in detail", "Fake OpenAI  fake-openai", "Parked until", "+1")
	d.Press("b")
	waitText(t, d, "billing picker", "billing type", "Automatic", "Enter select")
	d.Type("Credit")
	d.Press("enter")
	waitText(t, d, "billing shown", "plan: Credit")
	d.Press("o")
	d.Type("X-Session-Id")
	d.Press("enter")
	waitText(t, d, "header shown", "session header: X-Session-Id")
	if p := provCfg(f, "fake-openai"); p.Billing != "credit" || p.SessionHeader != "X-Session-Id" {
		t.Fatalf("not saved: %+v", p)
	}
	d.Press("space") // başka bir sağlayıcı kaydı iki alanı korur
	ok := d.Wait(func(string) bool { return !provCfg(f, "fake-openai").Enabled }, 5*time.Second)
	if p := provCfg(f, "fake-openai"); !ok || p.Billing != "credit" || p.SessionHeader != "X-Session-Id" {
		t.Fatalf("fields lost: %+v", p)
	}
	d.Press("o")
	for range "X-Session-Id" {
		d.Press("backspace")
	}
	d.Press("enter")
	if !d.Wait(func(string) bool { return provCfg(f, "fake-openai").SessionHeader == "" }, 5*time.Second) {
		t.Fatalf("header not cleared:\n%s", d.Text())
	}

	d.Press("enter", "down", "down", "c") // üçüncü model
	waitText(t, d, "unpark confirm", "Clear the park of "+slashModel)
	d.Press("y")
	waitText(t, d, "unparked", "Park cleared")
	if len(queries) != 1 || queries[0] != "model=fake-openai%2Fm-x" {
		t.Fatalf("query: %v", queries)
	}
	d.Press("C", "y")
	waitText(t, d, "unpark all", "All parks cleared")
	health, err := c.Health(t.Context())
	if err != nil || len(health) != 0 || len(queries) != 2 || queries[1] != "" {
		t.Fatalf("health %+v err %v queries %v", health, err, queries)
	}
}
