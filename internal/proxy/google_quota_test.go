package proxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
	"github.com/tekinaltun/llm-router/internal/quota"
	"github.com/tekinaltun/llm-router/internal/router"
	"github.com/tekinaltun/llm-router/internal/secure"
	"github.com/tekinaltun/llm-router/internal/state"
	"github.com/tekinaltun/llm-router/internal/store"
)

// google429, Google'ın 429 gövdesi; delay boşsa RetryInfo yoktur.
func google429(delay string, quotaIDs ...string) string {
	b := `{"error":{"code":429,"message":"You exceeded your current quota. Please retry in 34.2s.","status":"RESOURCE_EXHAUSTED","details":[` +
		`{"@type":"type.googleapis.com/google.rpc.Help","links":[]},{"@type":"type.googleapis.com/google.rpc.QuotaFailure","violations":[`
	for i, id := range quotaIDs {
		if i > 0 {
			b += ","
		}
		b += `{"quotaMetric":"m","quotaId":"` + id + `","quotaValue":"20"}`
	}
	b += `]}`
	if delay != "" {
		b += `,{"@type":"type.googleapis.com/google.rpc.RetryInfo","retryDelay":"` + delay + `"}`
	}
	return b + `]}}`
}

func TestGoogleQuotaBody(t *testing.T) {
	const day, minute = "GenerateRequestsPerDayPerProjectPerModel-FreeTier", "GenerateRequestsPerMinutePerProjectPerModel-FreeTier"
	winter := time.Date(2026, 12, 18, 15, 40, 0, 0, time.UTC)
	summer := time.Date(2026, 7, 2, 3, 0, 0, 0, time.UTC) // Pasifik'te hâlâ 1 Temmuz
	dst := time.Date(2026, 3, 8, 9, 0, 0, 0, time.UTC)    // yaz saatine geçilen gün, 01:00 PST
	midnight := time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC)
	msgUntil := winter.Add(34200 * time.Millisecond)
	for _, c := range []struct {
		name, body string
		now        time.Time
		kind       string
		until      time.Time
		exact      bool
	}{
		{"günlük, kış", google429("34s", day), winter, "quota", midnight, true},
		{"günlük, yaz", google429("", day), summer, "quota", time.Date(2026, 7, 2, 7, 0, 0, 0, time.UTC), true},
		{"günlük, saat değişimi", google429("", day), dst, "quota", time.Date(2026, 3, 9, 7, 0, 0, 0, time.UTC), true},
		{"günlük dakikalığı yener", google429("34s", minute, day), winter, "quota", midnight, true},
		{"dizi gövde", "[" + google429("", day) + "\n]", winter, "quota", midnight, true},
		{"akış olayı", "data: " + google429("", day) + "\n\n", winter, "quota", midnight, true},
		{"dakikalık", google429("56s", minute), winter, "rate", winter.Add(56 * time.Second), true},
		{"dakikalık, süre yalnız mesajda", google429("", minute), winter, "rate", msgUntil, false},
		{"tanınmayan sınır", google429("56s", "Other"), winter, "quota", msgUntil, false},
		{"başka sağlayıcı", `{"error":{"message":"quota PerDay","details":"PerDay"}}`, winter, "quota", msgUntil, false},
		{"json değil", "PerDay", winter, "quota", msgUntil, false},
	} {
		ex, ok := classifyExhaustion(429, http.Header{}, "You exceeded your current quota. Please retry in 34.2s.", c.now)
		if !ok {
			t.Fatal("tükenme sayılmadı")
		}
		ex.applyGoogle([]byte(c.body), c.now)
		if ex.kind != c.kind || !ex.until.Equal(c.until) || ex.exact != c.exact || ex.account {
			t.Errorf("%s: %+v, beklenen %s %v", c.name, ex, c.kind, c.until)
		}
	}
}

func quotaTestProxy(t *testing.T) (*Proxy, *store.Store) {
	t.Helper()
	st, err := store.Open(t.TempDir() + "/r.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return New(&state.App{Store: st, Bus: state.NewBus()}), st
}

// Bildirilen süre tahmini üst sınırı (6 saat) aşabilir; dakikalık bekleme ise önceki hatalarla uzamaz.
func TestMarkExhaustedKeepsReportedReset(t *testing.T) {
	p, st := quotaTestProxy(t)
	far := time.Now().Add(20 * time.Hour)
	p.markExhausted(config.Default(), core.Model{ID: "g/day"}, exhaustion{kind: "quota", until: far, exact: true}, "x")
	if _, until, _, _ := st.Health("g/day"); until.Sub(far).Abs() > time.Second {
		t.Fatalf("günlük bekleme %v, beklenen %v", until, far)
	}
	near := time.Now().Add(50 * time.Second)
	st.SetHealth("g/min", 9, time.Time{}, "")
	p.markExhausted(config.Default(), core.Model{ID: "g/min"}, exhaustion{kind: "rate", until: near, exact: true}, "x")
	if _, until, _, _ := st.Health("g/min"); until.Sub(near).Abs() > time.Second {
		t.Fatalf("dakikalık bekleme %v, beklenen %v", until, near)
	}
}

// HTTP 200 ile gelen Google hatasında da gövdedeki sınır türü kullanılır.
func TestMarkBodyErrorReadsGoogleQuota(t *testing.T) {
	p, st := quotaTestProxy(t)
	body := google429("34s", "GenerateRequestsPerDayPerProjectPerModel-FreeTier")
	p.markBodyError(config.Default(), core.Model{ID: "g/a"}, &http.Response{StatusCode: 200}, "upstream", providerErrorMessage([]byte(body)), []byte("data: "+body+"\n\n"))
	want := pacificMidnight(time.Now())
	if _, until, _, _ := st.Health("g/a"); until.Sub(want).Abs() > time.Second {
		t.Fatalf("bekleme %v, beklenen %v", until, want)
	}
}

type freeList struct{}

func (freeList) State(string, string) (quota.State, string) { return quota.Unknown, "" }
func (freeList) Free(_, upstream string) (bool, bool)       { return upstream == "listed", true }

// Hesap geneli beklemede kardeşler de güncel ücretsiz listeye göre ayrılır.
func TestExhaustionUsesEffectiveClass(t *testing.T) {
	p, st := quotaTestProxy(t)
	p.App.Engine = &router.Engine{Quota: freeList{}}
	cfg := config.Default()
	cfg.Providers = []config.Provider{{ID: "cr", BaseURL: "https://cr.example.com/v1", Billing: "credit", Enabled: true}}
	price := core.Price{InputPerMTok: 1, OutputPerMTok: 1}
	cfg.Models = []core.Model{
		{ID: "cr/paid", ProviderID: "cr", UpstreamID: "paid", Enabled: true, Price: price},
		{ID: "cr/listed", ProviderID: "cr", UpstreamID: "listed", Enabled: true, Price: price},
		{ID: "cr/old", ProviderID: "cr", UpstreamID: "old:free", Enabled: true},
	}
	p.markExhausted(cfg, cfg.Models[0], exhaustion{account: true, kind: "balance"}, "bakiye bitti")
	for id, parked := range map[string]bool{"cr/paid": true, "cr/listed": false, "cr/old": true} {
		if _, until, _, _ := st.Health(id); until.IsZero() == parked {
			t.Errorf("%s: bekleme %v, beklenen %v", id, until, parked)
		}
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type emptyCredit struct{}

func (emptyCredit) State(prov, _ string) (quota.State, string) {
	if prov == "a" {
		return quota.Empty, "bakiye 0"
	}
	return quota.Unknown, ""
}
func (emptyCredit) Free(string, string) (bool, bool) { return false, false }

// Yanlış ya da eski "kota bitti" bilgisi isteği düşürmez: B 429 verince sona alınan A
// denenir. B'nin beklemesi Google gövdesindeki günlük sınırdan gelir.
func TestEmptyModelStillServesAsFailover(t *testing.T) {
	for _, aStatus := range []int{200, 500} {
		t.Setenv("PATH", t.TempDir()) // keyring güvenliği
		dir := t.TempDir()
		st, err := store.Open(dir + "/r.db")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { st.Close() })
		vault, _, err := secure.LoadVault(dir)
		if err != nil {
			t.Fatal(err)
		}
		cfg := config.Default()
		cfg.Providers, cfg.Models = nil, nil
		for _, id := range []string{"a", "b"} {
			base := "https://" + id + ".example.com/v1"
			cfg.Providers = append(cfg.Providers, config.Provider{ID: id, Name: id, Kind: "custom", BaseURL: base, OpenAIBaseURL: base,
				AuthStyle: "none", Billing: "credit", Enabled: true})
			cfg.Models = append(cfg.Models, core.Model{ID: id + "/m", ProviderID: id, UpstreamID: "m", DisplayName: id, ContextWindow: 100000,
				Capabilities: []string{core.CapText}, Enabled: true, Price: core.Price{InputPerMTok: 1, OutputPerMTok: 1}})
		}
		cfg.Routing.Routes = []config.CustomRoute{{Name: "r", Models: []string{"a/m", "b/m"}}}
		app := state.New(cfg, dir+"/config.json", dir, st, vault, "test")
		app.Engine.Quota = emptyCredit{}
		var hosts []string
		app.Registry.Client(false).Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
			hosts = append(hosts, r.URL.Host)
			status, body := aStatus, `{"id":"c","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"tamam"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`
			if aStatus != 200 {
				body = `{"error":{"message":"x"}}`
			}
			if r.URL.Host == "b.example.com" {
				status, body = 429, google429("34s", "GenerateRequestsPerDayPerProjectPerModel-FreeTier")
			}
			return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
		})
		ts := httptest.NewServer(New(app).APIHandler(false, "loopback"))
		t.Cleanup(ts.Close)
		resp, err := http.Post(ts.URL+"/v1/chat/completions", "application/json", strings.NewReader(`{"model":"r","messages":[{"role":"user","content":"hi"}]}`))
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if got := strings.Join(hosts, ","); got != "b.example.com,a.example.com" {
			t.Fatalf("denenenler %s: %d %s", got, resp.StatusCode, body)
		}
		if aStatus == 200 {
			if resp.StatusCode != 200 || !strings.Contains(string(body), "tamam") {
				t.Fatalf("%d %s", resp.StatusCode, body)
			}
		} else if !strings.Contains(string(body), "Neden: 1 hız sınırı, 1 sunucu hatası.") { // A ayrıca "elendi" sayılmaz
			t.Fatalf("503 nedeni: %s", body)
		}
		want := pacificMidnight(time.Now())
		if _, until, _, _ := st.Health("b/m"); until.Sub(want).Abs() > time.Second {
			t.Fatalf("bekleme %v, beklenen %v", until, want)
		}
	}
}
