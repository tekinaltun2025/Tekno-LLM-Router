package router

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
	"github.com/tekinaltun/llm-router/internal/store"
)

// balancedEngine, her sınıftan sağlayıcılarla gerçek depolu bir motor kurar.
// free1/free2 ücretsiz, sub1/sub2 abonelik, local yerel, cr1/cr2 kredi, cr3/cr4 fiyatı bilinmeyen kredi.
// sub1/c fiyatı bilinmeyen abonelik modeli.
func balancedEngine(t *testing.T, routes ...config.CustomRoute) (*Engine, *config.Config, *store.Store) {
	t.Helper()
	st, err := store.Open(t.TempDir() + "/r.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	cfg := config.Default()
	cfg.Providers, cfg.Models = nil, nil
	add := func(id, base string, sub bool, prices ...float64) {
		cfg.Providers = append(cfg.Providers, config.Provider{ID: id, Name: id, Kind: "custom", BaseURL: base,
			OpenAIBaseURL: base, Enabled: true, Subscription: sub})
		for i, pr := range prices {
			mid := id + "/" + string(rune('a'+i))
			cfg.Models = append(cfg.Models, core.Model{ID: mid, ProviderID: id, UpstreamID: mid, DisplayName: mid,
				ContextWindow: 100000, Capabilities: []string{core.CapText}, Enabled: true,
				Price: core.Price{InputPerMTok: pr, OutputPerMTok: pr}})
		}
	}
	add("free1", "https://free1.example.com/v1", false, 0)
	add("free2", "https://free2.example.com/v1", false, 0)
	add("sub1", "https://sub1.example.com/v1", true, 5, 2, 0)
	add("sub2", "https://sub2.example.com/v1", true, 1)
	add("local", "http://127.0.0.1:8002/v1", false, 0)
	add("cr1", "https://cr1.example.com/v1", false, 9, 3)
	add("cr2", "https://cr2.example.com/v1", false, 4)
	add("cr3", "https://cr3.example.com/v1", false, 0)
	cfg.Providers[len(cfg.Providers)-1].Billing = "credit"
	add("cr4", "https://cr4.example.com/v1", false, 0)
	cfg.Providers[len(cfg.Providers)-1].Billing = "credit"
	cfg.Routing.Routes = routes
	return New(func() *config.Config { return cfg }, st), cfg, st
}

func bal(models ...string) config.CustomRoute {
	return config.CustomRoute{Name: "b", Mode: "balanced", Models: models}
}

func use(t *testing.T, st *store.Store, prov string, tokens int64) {
	t.Helper()
	if _, err := st.IncrQuotaN("provider:"+prov, "tokens_day", time.Now().UTC().Format("2006-01-02"), tokens); err != nil {
		t.Fatal(err)
	}
}

func ids(d *core.Decision) []string {
	var out []string
	for _, c := range d.Candidates {
		out = append(out, c.ModelID)
	}
	return out
}

func decide(t *testing.T, e *Engine, in Input) *core.Decision {
	t.Helper()
	d, err := e.Decide(in)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func wantIDs(t *testing.T, d *core.Decision, want ...string) {
	t.Helper()
	if got := ids(d); !reflect.DeepEqual(got, want) {
		t.Fatalf("adaylar %v, beklenen %v", got, want)
	}
}

func TestBalancedOrder(t *testing.T) {
	cases := []struct {
		name  string
		route []string
		used  map[string]int64
		want  []string
	}{
		{"sınıf sırası", []string{"cr1/a", "local/a", "sub1/a", "free1/a"}, map[string]int64{"free1": 900, "sub1": 500},
			[]string{"free1/a", "sub1/a", "local/a", "cr1/a"}},
		{"ücretsizde az kullanılan önce", []string{"free1/a", "free2/a"}, map[string]int64{"free1": 10, "free2": 5},
			[]string{"free2/a", "free1/a"}},
		{"ücretsizde eşitlik listenin sırası", []string{"free2/a", "free1/a"}, nil, []string{"free2/a", "free1/a"}},
		{"abonelikte önce kullanım, sonra fiyat", []string{"sub2/a", "sub1/a", "sub1/b"}, map[string]int64{"sub2": 10, "sub1": 1},
			[]string{"sub1/b", "sub1/a", "sub2/a"}},
		{"kredide bilinmeyen fiyat yerelden sonra", []string{"cr3/a", "local/a", "free1/a"}, nil,
			[]string{"free1/a", "local/a", "cr3/a"}},
		{"kredide önce fiyat", []string{"cr1/a", "cr2/a", "cr1/b"}, map[string]int64{"cr1": 100},
			[]string{"cr1/b", "cr2/a", "cr1/a"}},
		{"kredide bilinmeyen fiyat en sonda, listenin sırasıyla", []string{"cr3/a", "cr1/a", "cr4/a", "cr2/a"}, map[string]int64{"cr3": 100},
			[]string{"cr2/a", "cr1/a", "cr3/a", "cr4/a"}},
		{"abonelikte bilinmeyen fiyat sağlayıcısının sonunda", []string{"sub1/c", "sub2/a", "sub1/a", "sub1/b"}, map[string]int64{"sub2": 10, "sub1": 1},
			[]string{"sub1/b", "sub1/a", "sub1/c", "sub2/a"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e, _, st := balancedEngine(t, bal(c.route...))
			for p, n := range c.used {
				use(t, st, p, n)
			}
			d := decide(t, e, Input{Parsed: customRouteRequest("b")})
			wantIDs(t, d, c.want...)
			if !d.SilentFailover || !strings.Contains(d.Reason, "dengeli") {
				t.Fatalf("karar %+v", d)
			}
		})
	}
}

func TestBalancedSticky(t *testing.T) {
	e, _, st := balancedEngine(t, bal("free1/a", "free2/a"))
	in := Input{PersonID: "p", Parsed: customRouteRequest("b")}
	d := decide(t, e, in)
	if d.ModelID != "free1/a" || d.SessionID != core.ConversationKey(in.Parsed) || !strings.Contains(d.Reason, "ücretsiz; bugün en az kullanılan") {
		t.Fatalf("ilk karar %+v", d)
	}
	use(t, st, "free1", 100)
	d = decide(t, e, in)
	if wantIDs(t, d, "free1/a", "free2/a"); !strings.Contains(d.Reason, "oturum aynı sağlayıcıda tutuldu") {
		t.Fatalf("neden %q", d.Reason)
	}
	// Başka konuşma ve sabitlemesiz istek en az kullanılana gider.
	other := customRouteRequest("b")
	other.System = "başka"
	wantIDs(t, decide(t, e, Input{PersonID: "p", Parsed: other}), "free2/a", "free1/a")
	noPin := in
	noPin.NoPin, noPin.NoPersist = true, true
	if d = decide(t, e, noPin); d.ModelID != "free2/a" || d.SessionID != "" {
		t.Fatalf("NoPin kararı %+v", d)
	}
	if err := e.RebindAfterFailover("p", core.ConversationKey(in.Parsed), "", "", "", "free2/a"); err != nil {
		t.Fatal(err)
	}
	use(t, st, "free2", 500)
	wantIDs(t, decide(t, e, in), "free2/a", "free1/a")
	// Boşta kalma süresi dolunca yapışkanlık biter.
	e.Now = func() time.Time { return time.Now().Add(3 * time.Hour) }
	if d = decide(t, e, in); strings.Contains(d.Reason, "oturum aynı") {
		t.Fatalf("eski oturum tutuldu: %q", d.Reason)
	}
}

// Yapışkanlık konuşmayı daha pahalı sınıfta tutmamalı.
func TestBalancedStickyNeverHoldsWorseClass(t *testing.T) {
	e, _, st := balancedEngine(t, bal("cr1/a", "cr2/a", "free1/a"))
	in := Input{PersonID: "p", Parsed: customRouteRequest("b")}
	st.SetHealth("free1/a", 3, time.Now().Add(time.Hour), "")
	if err := e.RebindAfterFailover("p", core.ConversationKey(in.Parsed), "", "", "", "cr1/a"); err != nil {
		t.Fatal(err)
	}
	wantIDs(t, decide(t, e, in), "cr1/a", "cr2/a") // aynı sınıfta yapışkan kalır
	if err := st.ClearHealth("free1/a"); err != nil {
		t.Fatal(err)
	}
	wantIDs(t, decide(t, e, in), "free1/a", "cr2/a", "cr1/a")
	if s, ok, _ := st.GetSession("p", core.ConversationKey(in.Parsed)); !ok || s.Model != "free1/a" {
		t.Fatalf("oturum yeni seçime geçmedi: %+v", s)
	}
}

func TestExplicitFallbackRoute(t *testing.T) {
	e, cfg, st := balancedEngine(t, bal("cr1/a", "free1/a", "local/a"))
	if _, err := e.Decide(Input{Parsed: customRouteRequest("yok/model")}); !errors.Is(err, ErrUnknownModel) {
		t.Fatalf("ayar boşken: %v", err)
	}
	d := decide(t, e, Input{Parsed: customRouteRequest("cr1/a")})
	if wantIDs(t, d, "cr1/a"); d.SilentFailover {
		t.Fatal("ayar boşken sessiz geçiş açık")
	}
	cfg.Routing.ExplicitFallbackRoute = "silinmis"
	if _, err := e.Decide(Input{Parsed: customRouteRequest("yok/model")}); !errors.Is(err, ErrUnknownModel) {
		t.Fatalf("sahipsiz ad yok sayılmalı: %v", err)
	}

	cfg.Routing.ExplicitFallbackRoute = "b"
	d = decide(t, e, Input{Parsed: customRouteRequest("cr1/a")})
	wantIDs(t, d, "cr1/a", "free1/a", "local/a")
	if !d.SilentFailover || !d.Manual || d.Rule != "explicit_model" {
		t.Fatalf("karar %+v", d)
	}
	warned := func(d *core.Decision, want string) {
		t.Helper()
		if d.Rule != "custom_route:b" || !strings.Contains(strings.Join(d.Warnings, "|"), want) {
			t.Fatalf("kural %s, uyarılar %q", d.Rule, d.Warnings)
		}
	}
	st.SetHealth("cr1/a", 3, time.Now().Add(time.Hour), "balance: x")
	d = decide(t, e, Input{Parsed: customRouteRequest("cr1/a")})
	wantIDs(t, d, "free1/a", "local/a")
	warned(d, "cr1/a beklemede; 'b' yönlendirmesine geçildi")
	warned(decide(t, e, Input{Parsed: customRouteRequest("yok/model")}), "yok/model bilinmiyor")
	for i := range cfg.Models {
		if cfg.Models[i].ID == "cr2/a" {
			cfg.Models[i].Enabled = false
		}
	}
	warned(decide(t, e, Input{Parsed: customRouteRequest("cr2/a")}), "cr2/a kapalı")

	// Yedekte uygun aday kalmasa da sağlıklı model tek başına denenir.
	cfg.Routing.Routes = []config.CustomRoute{bal("cr1/a")}
	wantIDs(t, decide(t, e, Input{Parsed: customRouteRequest("free1/a")}), "free1/a")
	// Hem model beklemede hem yedekte aday yok: bugünkü gibi model yine denenir.
	d = decide(t, e, Input{Parsed: customRouteRequest("cr1/a")})
	if wantIDs(t, d, "cr1/a"); d.Rule != "explicit_model" || d.SilentFailover {
		t.Fatalf("karar %+v", d)
	}
}

func TestBackgroundRouteGate(t *testing.T) {
	e, cfg, st := balancedEngine(t, bal("cr1/a"), config.CustomRoute{Name: "bg", Models: []string{"free1/a"}})
	req := func(edit func(*core.ChatRequest)) Input {
		p := customRouteRequest("b")
		p.TaskHint = core.TaskBackground
		if edit != nil {
			edit(p)
		}
		return Input{Parsed: p}
	}
	if d := decide(t, e, req(nil)); d.ModelID != "cr1/a" {
		t.Fatalf("ayar boşken %s", d.ModelID)
	}
	cfg.Routing.BackgroundRoute = "bg"
	d := decide(t, e, req(func(p *core.ChatRequest) { p.EstTokens = 4000 }))
	if d.ModelID != "free1/a" || !strings.Contains(strings.Join(d.Warnings, "|"), "arka plan işi") {
		t.Fatalf("karar %+v", d)
	}
	st.SetHealth("free1/a", 3, time.Now().Add(time.Hour), "")
	if d := decide(t, e, req(nil)); d.ModelID != "cr1/a" || strings.Contains(strings.Join(d.Warnings, "|"), "arka plan işi") {
		t.Fatalf("arka plan adayı yokken istenen yönlendirmeye dönülmedi: %+v", d)
	}
	if err := st.ClearHealth(""); err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(*core.ChatRequest){
		"görev": func(p *core.ChatRequest) { p.TaskHint = "" },
		"araç":  func(p *core.ChatRequest) { p.ToolCount = 1 },
		"boyut": func(p *core.ChatRequest) { p.EstTokens = 4001 },
		"açık":  func(p *core.ChatRequest) { p.Model = "cr2/a" },
		"kendi": func(p *core.ChatRequest) { p.Model = "bg"; p.ToolCount = 1 },
	} {
		if d := decide(t, e, req(edit)); strings.Contains(strings.Join(d.Warnings, "|"), "arka plan işi") {
			t.Fatalf("%s: arka plan yönlendirmesi devreye girdi", name)
		}
	}
}

func TestCostClass(t *testing.T) {
	const remote, local = "https://api.example.com/v1", "http://127.0.0.1:8002/v1"
	cases := []struct {
		name  string
		prov  config.Provider
		id    string
		price float64
		want  string
	}{
		{"yerel her şeyi yener", config.Provider{BaseURL: local, Billing: "credit", Subscription: true}, "m", 5, ClassLocal},
		{"abonelik alanı", config.Provider{BaseURL: remote, Billing: "subscription"}, "m", 5, ClassSubscription},
		{"otomatik abonelik", config.Provider{BaseURL: remote, Subscription: true}, "m", 0, ClassSubscription},
		{"claudecode", config.Provider{BaseURL: local, Kind: "claudecode"}, "m", 0, ClassSubscription},
		{"billing eski aboneliği yener", config.Provider{BaseURL: remote, Subscription: true, Billing: "credit"}, "m", 5, ClassCredit},
		{"ücretsiz sağlayıcı, fiyatlı model", config.Provider{BaseURL: remote, Billing: "free"}, "m", 5, ClassFree},
		{"kredi :free", config.Provider{BaseURL: remote, Billing: "credit"}, "x/model:FREE", 0, ClassFree},
		{"kredi /free", config.Provider{BaseURL: remote, Billing: "credit"}, "kilo-auto/free", 0, ClassFree},
		{"kredi -free", config.Provider{BaseURL: remote, Billing: "credit"}, "glm-free", 0, ClassFree},
		{"kredi fiyatlı :free", config.Provider{BaseURL: remote, Billing: "credit"}, "x/model:free", 1, ClassCredit},
		{"kredi bilinmeyen fiyat", config.Provider{BaseURL: remote, Billing: "credit", FreeTier: true}, "x/model", 0, ClassCredit},
		{"kredi fiyatlı", config.Provider{BaseURL: remote, Billing: "credit"}, "x/model", 1, ClassCredit},
		{"otomatik ücretsiz katman", config.Provider{BaseURL: remote, FreeTier: true}, "m", 5, ClassFree},
		{"otomatik fiyatlı", config.Provider{BaseURL: remote}, "m", 5, ClassCredit},
		{"otomatik sıfır fiyat", config.Provider{BaseURL: remote}, "m", 0, ClassFree},
	}
	for _, c := range cases {
		price := core.Price{OutputPerMTok: c.price}
		if got := CostClass(core.Model{ID: "p/" + c.id, UpstreamID: c.id, Price: price}, c.prov); got != c.want {
			t.Errorf("%s: %s, beklenen %s", c.name, got, c.want)
		}
		if got := CostClass(core.Model{ID: "p/" + c.id, Price: price}, c.prov); got != c.want {
			t.Errorf("%s (upstream adı boş): %s, beklenen %s", c.name, got, c.want)
		}
	}
}

func TestDetectBackground(t *testing.T) {
	cases := []struct {
		system, user string
		want         bool
	}{
		{"Generate a short title for this conversation", "hello", true},
		{"", "Bu konuşmaya kısa bir başlık yaz", true},
		{"", "Şu metni İngilizceye çevir: merhaba dünya", true},
		{"", "summarize the following", true},
		{"", "Give this chat a title.", true},
		{"", "Give this conversation a title", true},
		{"", "Please name this conversation", true},
		{"", "Fix the bug in my CSS transform: translate(10px) does not work", false},
		{"", "translateX(10px)", false},
		{"", "document.title = x", false},
		{"", "the summary_table function fails", false},
		{"", "set title.text and label_id", false},
		{"", "Why does this fail? " + strings.Repeat("x = 1\n", 60) + "// summarize the rows", true}, // sondaki 300 harfte
		{"", "özetler misin", true},
		{"", "Bunu özetleyin", true},
		{"", "I need this summarized", true},
		{"", "get it translated", true},
		{"", "bunları sınıflandırır mısın", true},
		{"", "Translate this.", true},
		{"", "summarize_rows(x) fails, label_id too", false},
		{"", "summarize(rows) returns nil, why?", false},
		{"", "What is the title of this book?", false},
		{"Generate a concise, 3-5 word title summarizing the chat history.", "hello", true},
		{"", "Generate a concise, 3-5 word title with an emoji summarizing the chat history.", true},
		{"", "I am summarizing this for my boss, can you help: ...", true},
		{"", "What is a title deed?", false},
		{"", "Write an HTML page and give the header a title", false},
		{"", strings.Repeat("plain words ", 84) + "\n\nsummarize this", true},
		{"", "Why does this fail? " + strings.Repeat("x = 1\n", 80) + "summarize(rows)\n" + strings.Repeat("y = 2\n", 80) + "What is wrong here?", false},
	}
	for _, c := range cases {
		p := &core.ChatRequest{System: c.system, Messages: []core.Message{
			{Role: "user", Content: []core.Content{{Type: "text", Text: c.user}}}}}
		if task, _ := detectTask(p); (task == core.TaskBackground) != c.want {
			t.Errorf("%q / %.60q → %s", c.system, c.user, task)
		}
	}
}

func TestExplicitFallbackDisabledModel(t *testing.T) {
	e, cfg, _ := balancedEngine(t, bal("free1/a"))
	cfg.Routing.ExplicitFallbackRoute = "b"
	for i := range cfg.Models {
		if cfg.Models[i].ID == "cr1/a" {
			cfg.Models[i].Enabled = false
		}
	}
	d := decide(t, e, Input{Parsed: customRouteRequest("cr1/a")})
	if wantIDs(t, d, "free1/a"); !strings.Contains(strings.Join(d.Warnings, "|"), "cr1/a kapalı; 'b'") {
		t.Fatalf("uyarı %v", d.Warnings)
	}
}
