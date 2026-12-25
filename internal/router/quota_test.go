package router

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
	"github.com/tekinaltun/llm-router/internal/quota"
	"github.com/tekinaltun/llm-router/internal/store"
)

// fakeQuota: state "sağlayıcı/sınıf" -> durum; free "sağlayıcı" -> ücretsiz upstream kimlikleri.
type fakeQuota struct {
	state map[string]quota.State
	free  map[string][]string
	note  string
}

func (f *fakeQuota) State(prov, class string) (quota.State, string) {
	if s, ok := f.state[prov+"/"+class]; ok {
		return s, f.note
	}
	return quota.Unknown, ""
}

func (f *fakeQuota) Free(prov, upstream string) (bool, bool) {
	list, known := f.free[prov]
	return contains(list, upstream), known
}

func setModel(cfg *config.Config, id string, edit func(*core.Model)) {
	for i := range cfg.Models {
		if cfg.Models[i].ID == id {
			edit(&cfg.Models[i])
		}
	}
}

func TestQuotaClass(t *testing.T) {
	const remote = "https://api.example.com/v1"
	q := &fakeQuota{free: map[string][]string{"p": {"listed"}}}
	e := &Engine{Quota: q}
	for _, c := range []struct {
		name string
		prov config.Provider
		m    core.Model
		want string
	}{
		{"listede", config.Provider{Billing: "credit"}, core.Model{UpstreamID: "listed", Price: core.Price{InputPerMTok: 3}}, ClassFree},
		{"büyük harf", config.Provider{Billing: "credit"}, core.Model{UpstreamID: "Listed"}, ClassFree},
		{"sıfır fiyat ama listede yok", config.Provider{}, core.Model{UpstreamID: "x"}, ClassCredit},
		{"son ek ama listede yok", config.Provider{Billing: "credit", FreeTier: true}, core.Model{UpstreamID: "x:free"}, ClassCredit},
		{"kullanıcı işareti", config.Provider{Billing: "credit"}, core.Model{UpstreamID: "x", Free: true}, ClassFree},
		{"ücretsiz sağlayıcı", config.Provider{Billing: "free"}, core.Model{UpstreamID: "x"}, ClassFree},
		{"ücretsiz katman", config.Provider{FreeTier: true}, core.Model{UpstreamID: "x"}, ClassFree},
		{"abonelik", config.Provider{Billing: "subscription"}, core.Model{UpstreamID: "x"}, ClassSubscription},
		{"yerel", config.Provider{BaseURL: "http://127.0.0.1:1/v1"}, core.Model{UpstreamID: "listed"}, ClassLocal},
		{"upstream adı yok", config.Provider{}, core.Model{ID: "p/x"}, ClassFree},
	} {
		c.prov.ID = "p"
		if c.prov.BaseURL == "" {
			c.prov.BaseURL = remote
		}
		if got := e.Class(c.m, c.prov); got != c.want {
			t.Errorf("%s: %s, beklenen %s", c.name, got, c.want)
		}
		for _, off := range []*Engine{nil, {}, {Quota: &fakeQuota{}}} {
			if got := off.Class(c.m, c.prov); got != CostClass(c.m, c.prov) {
				t.Errorf("%s: kota bilgisi yokken %s", c.name, got)
			}
		}
	}
}

// Bakiye bitince aynı sağlayıcının ücretsiz modeli seçilir; bakiye gelince paralı model geri döner.
func TestQuotaEmptyCreditKeepsFreeAndRecovers(t *testing.T) {
	e, cfg, _ := balancedEngine(t, config.CustomRoute{Name: "b", Models: []string{"cr1/a", "cr1/b"}})
	setModel(cfg, "cr1/b", func(m *core.Model) { m.Free = true })
	before := *cfg
	before.Models = append([]core.Model(nil), cfg.Models...)
	q := &fakeQuota{state: map[string]quota.State{"cr1/credit": quota.Empty}, note: "bakiye 0; ücretsiz modeller kapalı değil"}
	e.Quota = q
	d := decide(t, e, Input{Parsed: customRouteRequest("b")})
	wantIDs(t, d, "cr1/b", "cr1/a") // elenmez, sona alınır
	if len(d.Rejected) != 0 || !strings.Contains(strings.Join(d.Warnings, "|"), "cr1/a: kota bitti, sona alındı (kredi): "+q.note) {
		t.Fatalf("elenenler %q, uyarılar %q", d.Rejected, d.Warnings)
	}
	if !reflect.DeepEqual(before.Models, cfg.Models) || !reflect.DeepEqual(before.Routing, cfg.Routing) {
		t.Fatal("yapılandırma kota yüzünden değişti")
	}
	q.state["cr1/credit"] = quota.OK
	d = decide(t, e, Input{Parsed: customRouteRequest("b")})
	if wantIDs(t, d, "cr1/a", "cr1/b"); len(d.Warnings) != 0 {
		t.Fatalf("uyarılar %q", d.Warnings)
	}
}

func TestQuotaUnknownChangesNothing(t *testing.T) {
	models := []string{"cr3/a", "cr1/a", "local/a", "sub2/a", "sub1/c", "sub1/a", "free2/a", "free1/a", "cr2/a"}
	for _, mode := range []string{"", "balanced", "round_robin"} {
		var got [2]*core.Decision
		for i, view := range []quota.View{nil, &fakeQuota{}} {
			e, _, _ := balancedEngine(t, config.CustomRoute{Name: "b", Mode: mode, Models: models})
			e.Quota = view
			got[i] = decide(t, e, Input{Parsed: customRouteRequest("b")})
		}
		if !reflect.DeepEqual(got[0], got[1]) {
			t.Errorf("kip %q: %+v != %+v", mode, got[0], got[1])
		}
	}
}

func TestQuotaModelLeavingFreeListMovesToCredit(t *testing.T) {
	e, _, _ := balancedEngine(t, bal("free1/a", "sub1/a", "cr1/a"))
	q := &fakeQuota{free: map[string][]string{"free1": {"free1/a"}}}
	e.Quota = q
	in := Input{Parsed: customRouteRequest("b")}
	wantIDs(t, decide(t, e, in), "free1/a", "sub1/a", "cr1/a")
	q.free["free1"] = nil // liste biliniyor, model artık yok
	wantIDs(t, decide(t, e, in), "sub1/a", "cr1/a", "free1/a")
}

func TestQuotaAllEmptyFailsOpen(t *testing.T) {
	e, _, st := balancedEngine(t, bal("cr1/a", "sub1/a", "free1/a"))
	e.Quota = &fakeQuota{state: map[string]quota.State{"cr1/credit": quota.Empty, "sub1/subscription": quota.Empty}}
	st.SetHealth("free1/a", 3, time.Now().Add(time.Hour), "")
	d := decide(t, e, Input{Parsed: customRouteRequest("b")})
	wantIDs(t, d, "sub1/a", "cr1/a")
	// Kotası bitenler "elendi" diye sayılmaz; sağlık elemesi aynen kalır.
	if got := FormatCounts(ReasonCounts(d.Rejected)); got != "1 beklemede" {
		t.Fatalf("kısa neden %q (%q)", got, d.Rejected)
	}
}

func TestQuotaNeverRelaxesHardFilters(t *testing.T) {
	e, cfg, st := balancedEngine(t, bal("cr1/a", "local/a"))
	cfg.Routing.SensitiveOnlyLocal = true
	e.Quota = &fakeQuota{state: map[string]quota.State{"cr1/credit": quota.Empty, "local/local": quota.Empty}}
	in := Input{Parsed: customRouteRequest("b"), Sensitive: true}
	wantIDs(t, decide(t, e, in), "local/a") // yerel sınıf kotadan etkilenmez
	st.SetHealth("local/a", 3, time.Now().Add(time.Hour), "")
	if d, err := e.Decide(in); !errors.Is(err, ErrNoCandidate) {
		t.Fatalf("hassas istek uzak modele gitti: %+v %v", d, err)
	}
}

func TestQuotaLowOrder(t *testing.T) {
	e, _, st := balancedEngine(t, bal("free1/a", "free2/a", "sub1/a"))
	use(t, st, "free2", 100)
	q := &fakeQuota{state: map[string]quota.State{}}
	e.Quota = q
	in := Input{PersonID: "p", Parsed: customRouteRequest("b")}
	wantIDs(t, decide(t, e, in), "free1/a", "free2/a", "sub1/a") // oturum free1/a'da
	q.state["free1/free"] = quota.Low
	wantIDs(t, decide(t, e, in), "free2/a", "free1/a", "sub1/a")
	// Sınıfın hepsi azaldıysa sıra ve yapışkanlık eskisi gibidir.
	q.state["free2/free"] = quota.Low
	d := decide(t, e, in)
	if wantIDs(t, d, "free2/a", "free1/a", "sub1/a"); !strings.Contains(d.Reason, "oturum aynı") {
		t.Fatalf("neden %q", d.Reason)
	}
}

// Yapılandırma sırası (hata olursa sonraki) Low yüzünden değişmez.
func TestQuotaLowKeepsUserOrder(t *testing.T) {
	e, _, _ := balancedEngine(t, config.CustomRoute{Name: "b", Models: []string{"cr1/a", "cr2/a"}})
	e.Quota = &fakeQuota{state: map[string]quota.State{"cr1/credit": quota.Low}}
	wantIDs(t, decide(t, e, Input{Parsed: customRouteRequest("b")}), "cr1/a", "cr2/a")
}

func TestQuotaManualModel(t *testing.T) {
	e, cfg, _ := balancedEngine(t, bal("sub1/a", "cr2/a"))
	q := &fakeQuota{state: map[string]quota.State{"cr1/credit": quota.Empty}}
	e.Quota = q
	in := Input{Parsed: customRouteRequest("cr1/a")}
	wantIDs(t, decide(t, e, in), "cr1/a") // yedek yoksa elle seçim ezilmez
	cfg.Routing.ExplicitFallbackRoute = "b"
	d := decide(t, e, in)
	if wantIDs(t, d, "sub1/a", "cr2/a", "cr1/a"); !strings.Contains(strings.Join(d.Warnings, "|"), "cr1/a kotası bitmiş; 'b'") {
		t.Fatalf("uyarılar %q", d.Warnings)
	}
	// Yedekte de kota yoksa kullanıcının modeli yine başta.
	q.state["sub1/subscription"], q.state["cr2/credit"] = quota.Empty, quota.Empty
	wantIDs(t, decide(t, e, in), "cr1/a", "sub1/a", "cr2/a")
}

func TestQuotaBackgroundRoute(t *testing.T) {
	e, cfg, st := balancedEngine(t, bal("sub1/a"), config.CustomRoute{Name: "bg", Models: []string{"cr1/a"}})
	cfg.Routing.BackgroundRoute = "bg"
	q := &fakeQuota{state: map[string]quota.State{"cr1/credit": quota.Empty}}
	e.Quota = q
	p := customRouteRequest("b")
	p.TaskHint = core.TaskBackground
	wantIDs(t, decide(t, e, Input{Parsed: p}), "sub1/a")
	st.SetHealth("sub1/a", 3, time.Now().Add(time.Hour), "")
	wantIDs(t, decide(t, e, Input{Parsed: p}), "cr1/a") // başka aday yok: yine denenir
	q.state["cr1/credit"] = quota.OK
	wantIDs(t, decide(t, e, Input{Parsed: p}), "cr1/a")
}

// Kotası biten model her kipte zincirin sonundadır; öndekilerin sırası ve dönüşü bozulmaz.
func TestQuotaEmptyMovesToEndInEveryMode(t *testing.T) {
	for _, mode := range []string{"", "balanced", "random", "round_robin"} {
		e, _, _ := balancedEngine(t, config.CustomRoute{Name: "b", Mode: mode, Models: []string{"free1/a", "cr2/a", "cr1/a"}})
		e.Quota = &fakeQuota{state: map[string]quota.State{"free1/free": quota.Empty}}
		first := map[string]int{}
		for range 8 {
			in := Input{Parsed: customRouteRequest("b")}
			got := ids(decide(t, e, in))
			if len(got) != 3 || got[2] != "free1/a" {
				t.Fatalf("kip %q: %v", mode, got)
			}
			first[got[0]]++
		}
		if mode == "round_robin" && (first["cr1/a"] != 4 || first["cr2/a"] != 4) {
			t.Fatalf("dönüş dengesiz: %v", first)
		}
	}
}

// Oturumdaki model kotası bitince yapışkan kalmaz, ama zincirde durur.
func TestQuotaStickyReleasesEmpty(t *testing.T) {
	e, _, _ := balancedEngine(t, bal("free1/a", "free2/a"))
	q := &fakeQuota{state: map[string]quota.State{}}
	e.Quota = q
	in := Input{PersonID: "p", Parsed: customRouteRequest("b")}
	wantIDs(t, decide(t, e, in), "free1/a", "free2/a")
	q.state["free1/free"] = quota.Empty
	wantIDs(t, decide(t, e, in), "free2/a", "free1/a")
}

// autoEngine, "auto" isteği primary ve fallbacks kuralına düşen motor kurar.
func autoEngine(t *testing.T, primary string, fallbacks ...string) (*Engine, *config.Config, *store.Store, *fakeQuota) {
	t.Helper()
	e, cfg, st := balancedEngine(t)
	for i := range cfg.Models {
		cfg.Models[i].Quality = core.TierBest
	}
	cfg.Routing.DefaultTier = core.TierBalanced
	cfg.Routing.Rules = []config.RouteRule{{Task: core.TaskDefault, Tier: core.TierBalanced, Primary: primary, Fallbacks: fallbacks, Effort: "low"}}
	q := &fakeQuota{state: map[string]quota.State{}}
	e.Quota = q
	return e, cfg, st, q
}

// max_fallbacks sınırı kotası biten adayı zincirden düşürmez.
func TestQuotaAutoKeepsEmptyPastFallbackLimit(t *testing.T) {
	e, cfg, _, q := autoEngine(t, "sub2/a", "sub1/b", "cr1/b", "cr2/a")
	cfg.Routing.MaxFallbacks = 1
	in := Input{Parsed: customRouteRequest("auto")}
	wantIDs(t, decide(t, e, in), "sub2/a", "sub1/b")
	q.state["sub2/subscription"] = quota.Empty
	wantIDs(t, decide(t, e, in), "sub1/b", "cr1/b", "sub2/a")
	q.state["sub1/subscription"], q.state["cr1/credit"], q.state["cr2/credit"] = quota.Empty, quota.Empty, quota.Empty
	wantIDs(t, decide(t, e, in), "sub2/a", "sub1/b") // hepsi bittiyse bugünkü zincir
}

// Oturum, kotası biten modele çakılı kalmaz; kotalı aday yoksa kalır.
func TestQuotaSessionPin(t *testing.T) {
	e, cfg, st, q := autoEngine(t, "cr2/a", "cr1/a")
	p := customRouteRequest("auto")
	p.SessionHint = "s"
	in := Input{PersonID: "p", Parsed: p}
	pin := func(id string) {
		t.Helper()
		if err := e.RebindAfterFailover("p", "s", core.TaskDefault, core.TierBalanced, "low", id); err != nil {
			t.Fatal(err)
		}
	}
	session := func(want string) {
		t.Helper()
		if s, ok, _ := st.GetSession("p", "s"); !ok || s.Model != want {
			t.Fatalf("oturum %+v, beklenen %s", s, want)
		}
	}
	wantIDs(t, decide(t, e, in), "cr2/a", "cr1/a")
	if d := decide(t, e, in); !d.Pinned {
		t.Fatalf("oturum sabitlenmedi: %+v", d)
	}
	q.state["cr2/credit"] = quota.Empty
	dry := in
	dry.NoPersist = true
	wantIDs(t, decide(t, e, dry), "cr1/a", "cr2/a")
	session("cr2/a")
	wantIDs(t, decide(t, e, in), "cr1/a", "cr2/a")
	session("cr1/a")
	// Hepsi bittiyse oturum yer değiştirmez.
	q.state["cr1/credit"] = quota.Empty
	d := decide(t, e, in)
	if wantIDs(t, d, "cr1/a"); !d.Pinned {
		t.Fatalf("oturum bozuldu: %+v", d)
	}
	session("cr1/a")
	// Kuralda olmayan sabit model de zincirden düşmez.
	cfg.Routing.Rules[0].Fallbacks = nil
	delete(q.state, "cr2/credit")
	wantIDs(t, decide(t, e, in), "cr2/a", "cr1/a")
	pin("cr2/a")
	q.state["cr2/credit"] = quota.Empty
	wantIDs(t, decide(t, e, in), "cr2/a")
}

// Yalnız fiyatı 0 göründüğü için ücretsiz sayılan modelde hesabın genel kotası da geçerlidir.
func TestQuotaAssumedFreeUsesAccountState(t *testing.T) {
	both := map[string]quota.State{"free1/credit": quota.Empty, "free1/subscription": quota.Empty}
	for _, c := range []struct {
		name  string
		state map[string]quota.State
		edit  func(*config.Provider, *core.Model)
		list  []string
		last  bool // free1/a sona alınmalı
	}{
		{"hesap bitti", both, nil, nil, true},
		{"yalnız kredi biliniyor", map[string]quota.State{"free1/credit": quota.Empty}, nil, nil, true},
		{"azaldı", map[string]quota.State{"free1/credit": quota.Low}, nil, nil, true},
		{"abonelik sürüyor", map[string]quota.State{"free1/credit": quota.Empty, "free1/subscription": quota.OK}, nil, nil, false},
		{"kullanıcı işareti", both, func(_ *config.Provider, m *core.Model) { m.Free = true }, nil, false},
		{"ücretsiz sağlayıcı", both, func(p *config.Provider, _ *core.Model) { p.Billing = "free" }, nil, false},
		{"ücretsiz katman", both, func(p *config.Provider, _ *core.Model) { p.FreeTier = true }, nil, false},
		{"son ek", both, func(_ *config.Provider, m *core.Model) { m.UpstreamID = "x:free" }, nil, false},
		{"listede", both, nil, []string{"free1/a"}, false},
	} {
		e, cfg, _ := balancedEngine(t, bal("free1/a", "free2/a"))
		if c.edit != nil {
			c.edit(&cfg.Providers[0], &cfg.Models[0])
		}
		q := &fakeQuota{state: c.state}
		if c.list != nil {
			q.free = map[string][]string{"free1": c.list}
		}
		e.Quota = q
		want := []string{"free1/a", "free2/a"}
		if c.last {
			want = []string{"free2/a", "free1/a"}
		}
		if got := ids(decide(t, e, Input{Parsed: customRouteRequest("b")})); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, beklenen %v", c.name, got, want)
		}
	}
}

// Elle seçilen modelin kotası varken "hepsi bitmiş" denmez.
func TestQuotaManualWarningCoversWholeChain(t *testing.T) {
	e, cfg, _ := balancedEngine(t, bal("sub1/a"))
	cfg.Routing.ExplicitFallbackRoute = "b"
	q := &fakeQuota{state: map[string]quota.State{"sub1/subscription": quota.Empty}}
	e.Quota = q
	warns := func() string {
		d := decide(t, e, Input{Parsed: customRouteRequest("cr1/a")})
		wantIDs(t, d, "cr1/a", "sub1/a")
		return strings.Join(d.Warnings, "|")
	}
	if w := warns(); strings.Contains(w, "hepsinin") || !strings.Contains(w, "sub1/a: kota bitti, sona alındı") {
		t.Fatalf("uyarılar %q", w)
	}
	q.state["cr1/credit"] = quota.Empty
	if w := warns(); !strings.Contains(w, "hepsinin") {
		t.Fatalf("uyarılar %q", w)
	}
}
