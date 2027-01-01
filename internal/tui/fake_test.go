package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/tekinaltun/llm-router/internal/cli"
)

// fakeAPI, API'nin bellek içi sahtesidir; çağrıları "Yöntem:argümanlar" olarak kaydeder.
type fakeAPI struct {
	importMode string
	mu         sync.Mutex
	calls      []string
	errs       map[string]error // yöntem adı -> döndürülecek hata

	ov      cli.Overview
	people  []cli.Person
	provs   []cli.ProviderView
	models  []cli.Model
	routing cli.RoutingInfo
	reqs    []cli.RequestRecord
	detail  cli.RequestDetail
	me      cli.Me
	share   cli.SharingStatus
	quota   cli.QuotaReport

	putRouting map[string]any
	events     func(ctx context.Context) (<-chan cli.Event, error)
	secrets    []string // asla ekrana düşmemesi gereken değerler (anahtar/parola)
}

func (f *fakeAPI) rec(name string, args ...any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := name
	if len(args) > 0 {
		var p []string
		for _, a := range args {
			p = append(p, fmt.Sprint(a))
		}
		s += ":" + strings.Join(p, ",")
	}
	f.calls = append(f.calls, s)
	return f.errs[name]
}

func (f *fakeAPI) count(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func (f *fakeAPI) called(call string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if c == call {
			return true
		}
	}
	return false
}

func (f *fakeAPI) reset() {
	f.mu.Lock()
	f.calls = nil
	f.mu.Unlock()
}

func (f *fakeAPI) Setup(ctx context.Context, password string) error { return f.rec("Setup", password) }
func (f *fakeAPI) Me(ctx context.Context) (cli.Me, error)           { return f.me, f.rec("Me") }
func (f *fakeAPI) Overview(ctx context.Context) (cli.Overview, error) {
	return f.ov, f.rec("Overview")
}
func (f *fakeAPI) People(ctx context.Context) ([]cli.Person, error) {
	return f.people, f.rec("People")
}
func (f *fakeAPI) CreatePerson(ctx context.Context, name string) (cli.CreatedPerson, error) {
	err := f.rec("CreatePerson", name)
	return cli.CreatedPerson{Person: cli.Person{ID: "new", Name: name}, APIKey: "tk-created-key-0123456789"}, err
}
func (f *fakeAPI) SetPersonEnabled(ctx context.Context, id string, en bool) (string, error) {
	return "", f.rec("SetPersonEnabled", id, en)
}
func (f *fakeAPI) DeletePerson(ctx context.Context, id string) (string, error) {
	return "", f.rec("DeletePerson", id)
}
func (f *fakeAPI) ResetPersonKey(ctx context.Context, id string) (string, error) {
	return "tk-reset-key-9999", f.rec("ResetPersonKey", id)
}
func (f *fakeAPI) RevealPersonKey(ctx context.Context, id string) (string, error) {
	return "tk-revealed-key-5555", f.rec("RevealPersonKey", id)
}
func (f *fakeAPI) MasterKey(ctx context.Context, reset bool) (string, string, error) {
	return "tk-master-key-7777", "tk-mast", f.rec("MasterKey", reset)
}
func (f *fakeAPI) Providers(ctx context.Context) ([]cli.ProviderView, error) {
	return f.provs, f.rec("Providers")
}
func (f *fakeAPI) SetProviderEnabled(ctx context.Context, id string, en bool) error {
	return f.rec("SetProviderEnabled", id, en)
}
func (f *fakeAPI) SetProviderBilling(_ context.Context, id, billing string) error {
	f.rec("SetProviderBilling:" + id + ":" + billing)
	return nil
}

func (f *fakeAPI) SetProviderSessionHeader(_ context.Context, id, header string) error {
	f.rec("SetProviderSessionHeader:" + id + ":" + header)
	return nil
}

func (f *fakeAPI) SetProviderAutoAdd(_ context.Context, id string, on bool) error {
	f.rec(fmt.Sprintf("SetProviderAutoAdd:%s:%t", id, on))
	return nil
}

func (f *fakeAPI) ClearHealth(_ context.Context, model string) error {
	f.rec("ClearHealth:" + model)
	return nil
}

func (f *fakeAPI) ClearAllHealth(context.Context) error {
	f.rec("ClearAllHealth")
	return nil
}

func (f *fakeAPI) SetProviderSubscription(ctx context.Context, id string, on bool) error {
	return f.rec("SetProviderSubscription", id, on)
}
func (f *fakeAPI) SetProviderKey(ctx context.Context, id, key string) (string, error) {
	return "…" + key[len(key)-2:], f.rec("SetProviderKey", id, key)
}
func (f *fakeAPI) DeleteProviderKey(ctx context.Context, id string) error {
	return f.rec("DeleteProviderKey", id)
}
func (f *fakeAPI) TestProvider(ctx context.Context, id, base string, ap bool) (cli.TestResult, error) {
	err := f.rec("TestProvider", id)
	if err != nil {
		return cli.TestResult{}, err
	}
	if id == "bad" {
		return cli.TestResult{OK: false, Error: "upstream says: invalid api key provided (401)"}, nil
	}
	return cli.TestResult{OK: true, LatencyMS: 123}, nil
}
func (f *fakeAPI) DiscoverProvider(ctx context.Context, id string) (cli.DiscoverResult, error) {
	return cli.DiscoverResult{Total: 5, Added: 2, Skipped: 3}, f.rec("DiscoverProvider", id)
}
func (f *fakeAPI) Models(ctx context.Context) ([]cli.Model, error) { return f.models, f.rec("Models") }
func (f *fakeAPI) SetModelEnabled(ctx context.Context, id string, en bool) error {
	return f.rec("SetModelEnabled", id, en)
}
func (f *fakeAPI) AddModel(ctx context.Context, pid, up, name string) (cli.Model, error) {
	return cli.Model{"id": pid + "/" + up, "provider_id": pid}, f.rec("AddModel", pid, up, name)
}
func (f *fakeAPI) HideModel(ctx context.Context, id string) ([]string, error) {
	return []string{"chat"}, f.rec("HideModel", id)
}
func (f *fakeAPI) UnhideModel(ctx context.Context, id string) ([]string, error) {
	return []string{"chat"}, f.rec("UnhideModel", id)
}
func (f *fakeAPI) SetModelContext(_ context.Context, id string, tokens int64) error {
	return f.rec("SetModelContext", id, strconv.FormatInt(tokens, 10))
}

func (f *fakeAPI) SetModelFree(_ context.Context, id string, free bool) error {
	return f.rec("SetModelFree", id, strconv.FormatBool(free))
}
func (f *fakeAPI) RemoveModel(ctx context.Context, id string) ([]string, error) {
	return []string{"chat"}, f.rec("RemoveModel", id)
}
func (f *fakeAPI) Routing(ctx context.Context) (cli.RoutingInfo, error) {
	return f.routing, f.rec("Routing")
}
func (f *fakeAPI) PutRouting(ctx context.Context, r map[string]any) error {
	f.mu.Lock()
	f.putRouting = r
	f.routing = cli.RoutingInfo{Routing: r, DefaultTier: cli.Str(r["default_tier"])}
	f.mu.Unlock()
	return f.rec("PutRouting")
}
func (f *fakeAPI) PutDefaultTier(ctx context.Context, t string) error {
	return f.rec("PutDefaultTier", t)
}
func (f *fakeAPI) Requests(ctx context.Context, q cli.RequestQuery) ([]cli.RequestRecord, error) {
	return f.reqs, f.rec("Requests")
}
func (f *fakeAPI) Request(ctx context.Context, id string) (cli.RequestDetail, error) {
	return f.detail, f.rec("Request", id)
}
func (f *fakeAPI) PutSettings(ctx context.Context, p map[string]any) error {
	return f.rec("PutSettings", fmt.Sprint(p))
}
func (f *fakeAPI) Sharing(ctx context.Context) (cli.SharingStatus, error) {
	return f.share, f.rec("Sharing")
}
func (f *fakeAPI) SharingOff(ctx context.Context) error { return f.rec("SharingOff") }
func (f *fakeAPI) ChangePassword(ctx context.Context, cur, next string) error {
	return f.rec("ChangePassword", cur, next)
}
func (f *fakeAPI) ExportBackup(ctx context.Context) ([]byte, string, error) {
	return []byte(`{"backup":true}`), "tekno-llm-router-x.json", f.rec("ExportBackup")
}
func (f *fakeAPI) Events(ctx context.Context) (<-chan cli.Event, error) {
	if f.events != nil {
		return f.events(ctx)
	}
	ch := make(chan cli.Event)
	go func() { <-ctx.Done(); close(ch) }()
	return ch, nil
}

func (f *fakeAPI) Quotas(_ context.Context, refresh bool) (cli.QuotaReport, error) {
	return f.quota, f.rec("Quotas", refresh)
}

// --- veri üreticileri ------------------------------------------------------------

func pview(id, name, kind string, enabled, keyPresent bool, authNone bool) cli.ProviderView {
	p := map[string]any{"id": id, "name": name, "kind": kind, "enabled": enabled, "base_url": "https://api." + id + ".example/v1"}
	if authNone {
		p["auth_style"] = "none"
	}
	src := "missing"
	if keyPresent {
		src = "stored"
	}
	return cli.ProviderView{Provider: p, KeyPresent: keyPresent, KeySource: src, KeyHint: "OS keyring"}
}

func mdl(id, prov, name, quality string, enabled bool) cli.Model {
	return cli.Model{"id": id, "provider_id": prov, "display_name": name, "quality": quality, "enabled": enabled, "context_window": json64(128000)}
}

func json64(n int) any { return float64(n) }

func series(n int, month bool) []cli.DayPoint {
	var out []cli.DayPoint
	for i := 0; i < n; i++ {
		day := fmt.Sprintf("2026-12-%02d", i%28+1)
		if month {
			day = fmt.Sprintf("2026-%02d", i%12+1)
		}
		out = append(out, cli.DayPoint{Day: day, Requests: int64(10 + i*7%40), Tokens: int64(1000 * (i%9 + 1)), Errors: int64(i % 4)})
	}
	return out
}

func req(id, status, model, who string, ago time.Duration) cli.RequestRecord {
	return cli.RequestRecord{ID: id, TS: time.Now().Add(-ago), PersonName: who, Model: model, Provider: "p1", Task: "chat", Status: status,
		HTTPStatus: map[bool]int{true: 200, false: 502}[status == "ok"],
		Usage:      cli.Usage{InputTokens: 120, OutputTokens: 340}, Cost: cli.Cost{Total: 0.0042}, DurationMS: 1800}
}

// richAPI: uzun Türkçe adlar, 400 model, 12 yönlendirme, çok anahtar ve istek.
func richAPI() *fakeAPI {
	f := &fakeAPI{errs: map[string]error{}}
	f.me = cli.Me{Version: "3.0.2", Language: "tr", APIBase: "http://127.0.0.1:8787", AdminBase: "http://127.0.0.1:8788"}
	f.ov = cli.Overview{Version: "3.0.2", Language: "tr", DailySeries: series(30, false), MonthlySeries: series(12, true),
		Today:  cli.Totals{Requests: 1234, OK: 1200, Errors: 34, Tokens: 4_500_000, CacheRead: 12000, AvgMS: 2300},
		Month:  cli.Totals{Requests: 45000, OK: 44000, Errors: 1000, Tokens: 91_000_000, CacheRead: 400000},
		People: 14, PeopleTotal: 15, PeoplePaused: 1, CacheRatio: 0.37, CacheSamples: 900,
		URLs:    map[string]string{"local_api": "http://127.0.0.1:8787/v1", "admin": "http://127.0.0.1:8788"},
		Sharing: cli.SharingInfo{Mode: "network", Open: true}}
	for i := 0; i < 8; i++ {
		f.ov.ModelsMonth = append(f.ov.ModelsMonth, cli.StatRow{Key: fmt.Sprintf("çok-uzun-model-adı-şeker-ığdır-%d", i), Requests: int64(900 - i*70), Tokens: 1e6})
		f.ov.ProvidersMonth = append(f.ov.ProvidersMonth, cli.StatRow{Key: fmt.Sprintf("Sağlayıcı Çöğüş %d", i), Requests: int64(500 - i*40)})
		f.ov.PersonsMonth = append(f.ov.PersonsMonth, cli.StatRow{Key: fmt.Sprintf("Müşteri Şirketi İğdır %d", i), Requests: int64(300 - i*20)})
	}
	for i := 0; i < 40; i++ {
		st := "ok"
		if i%5 == 0 {
			st = "error"
		}
		f.ov.Recent = append(f.ov.Recent, req(fmt.Sprintf("r%d", i), st, fmt.Sprintf("çok-uzun-model-adı-%d", i), "Çağrı Merkezi Uygulaması", time.Duration(i)*time.Minute))
	}
	f.people = []cli.Person{{ID: "master", Name: "master", KeyPrefix: "tk-mast"}}
	for i := 0; i < 30; i++ {
		f.people = append(f.people, cli.Person{ID: fmt.Sprintf("p%d", i), Name: fmt.Sprintf("Şirket İçi Çok Uzun Anahtar Adı Öğrenci %d", i),
			KeyPrefix: "tk-abcd", Disabled: i%7 == 3, LastUsed: time.Now().Add(-time.Duration(i) * time.Hour),
			Usage: cli.PersonUsage{RequestsDay: int64(i * 3), RequestsMonth: int64(i * 90), TokensMonth: int64(i) * 100000}})
	}
	f.provs = []cli.ProviderView{
		pview("p1", "Çok Uzun Sağlayıcı Adı İğdır Şeker Ürünleri A.Ş.", "builtin", true, true, false),
		pview("p2", "İkinci Sağlayıcı", "builtin", true, false, false),
		pview("lm", "LM Studio", "lmstudio", true, false, true),
		pview("bad", "Hatalı Sağlayıcı", "custom", false, true, false),
	}
	for i := 5; i < 20; i++ {
		f.provs = append(f.provs, pview(fmt.Sprintf("x%d", i), fmt.Sprintf("Sağlayıcı %d", i), "builtin", i%2 == 0, i%3 == 0, false))
	}
	for i := 0; i < 400; i++ {
		prov := []string{"p1", "p2", "lm", "bad"}[i%4]
		f.models = append(f.models, mdl(fmt.Sprintf("%s/çok-uzun-model-kimliği-ığdır-%03d", prov, i), prov, fmt.Sprintf("Çok Uzun Model Görünen Adı Şeker %03d", i), []string{"ekonomik", "dengeli", "en-iyi"}[i%3], i%5 != 0))
	}
	routing := map[string]any{"default_tier": "dengeli", "foo_unknown": "korunmalı", "rules": []any{map[string]any{"primary": "Hızlı Yol", "fallbacks": []any{"r1"}, "extra": "x"}}}
	var routes []any
	for i := 0; i < 12; i++ {
		var ms []any
		for j := 0; j < 6+i; j++ {
			ms = append(ms, f.models[(i*13+j*4)%len(f.models)].ID())
		}
		name := fmt.Sprintf("r%d", i)
		if i == 0 {
			name = "Hızlı Yol"
		}
		routes = append(routes, map[string]any{"name": name, "models": ms, "mode": []string{"", "random", "round_robin"}[i%3], "prompt": "", "custom_field": "korunur"})
	}
	routing["routes"] = routes
	f.routing = cli.RoutingInfo{Routing: routing, DefaultTier: "dengeli"}
	for i := 0; i < 300; i++ {
		st := "ok"
		if i%4 == 0 {
			st = "error"
		}
		f.reqs = append(f.reqs, req(fmt.Sprintf("q%d", i), st, fmt.Sprintf("çok-uzun-model-adı-%d", i%20), "Çağrı Merkezi", time.Duration(i)*time.Minute))
	}
	f.detail = cli.RequestDetail{Request: f.reqs[0], Attempts: []cli.Attempt{
		{Provider: "p1", Model: "çok-uzun-model", OK: false, HTTPStatus: 429, ErrorClass: "rate_limit", DurationMS: 800,
			Error: strings.Repeat("sağlayıcı hata metni çok uzun satır ", 12)},
		{Provider: "p2", Model: "yedek", OK: true, HTTPStatus: 200, DurationMS: 1500}}}
	f.detail.Request.Error = strings.Repeat("istek hatası ", 30)
	f.share = cli.SharingStatus{Mode: "network", Open: true, ActivePeople: 14}
	return f
}

// emptyAPI: hiç veri yok.
func emptyAPI() *fakeAPI {
	f := &fakeAPI{errs: map[string]error{}}
	f.me = cli.Me{Version: "3.0.2", Language: "tr"}
	f.routing = cli.RoutingInfo{Routing: map[string]any{"default_tier": "dengeli"}, DefaultTier: "dengeli"}
	return f
}

// --- sürücü --------------------------------------------------------------------

type harness struct {
	t    *testing.T
	m    Model
	api  *fakeAPI
	quit bool
}

// newHarness, sahte API ile modeli kurar; gecikmeli iletiler (debounce) hemen,
// durum satırı sayaçları hiç tetiklenmez.
func newHarness(t *testing.T, api *fakeAPI, w, h int) *harness {
	t.Helper()
	m := New(context.Background(), Options{API: api, Version: "3.0.2", BaseURL: "http://127.0.0.1:8788", ConfigPath: "/tmp/cfg.json",
		DataDir: "/tmp/data", LoginMethod: "token", Lang: "tr", Me: api.me, Debounce: time.Millisecond})
	m.tick = func(d time.Duration, f func(time.Time) tea.Msg) tea.Cmd {
		if d >= time.Second {
			return nil
		}
		return func() tea.Msg { return f(time.Now()) }
	}
	m.w, m.h = w, h
	hh := &harness{t: t, m: m, api: api}
	hh.run(m.Init())
	return hh
}

func (h *harness) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	switch x := msg.(type) {
	case nil:
	case tea.BatchMsg:
		for _, c := range x {
			h.run(c)
		}
	case tea.QuitMsg:
		h.quit = true
	default:
		if ty := fmt.Sprintf("%T", msg); strings.Contains(ty, "tea.") && strings.Contains(ty, "Msg") && !strings.Contains(ty, "tui.") {
			// ClipboardMsg gibi terminal iletileri: yok say
			return
		}
		h.send(msg)
	}
}

func (h *harness) send(msg tea.Msg) {
	m, cmd := h.m.update(msg)
	h.m = m
	h.run(cmd)
}

// press, tuş adını (örn. "enter", "shift+down", "n") iletir.
func (h *harness) press(keys ...string) {
	for _, k := range keys {
		h.send(KeyMsg(k))
	}
}

// typeText, metni karakter karakter yazar.
func (h *harness) typeText(s string) {
	for _, r := range s {
		h.send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func (h *harness) goTab(t tab) {
	h.press(string(rune('1' + int(t))))
}

// text, modelin ekranını ANSI'siz, satır satır verir.
func (h *harness) text() string { return renderPlain(h.m) }

func renderPlain(m Model) string {
	ls := m.Lines()
	for i := range ls {
		ls[i] = ansi.Strip(ls[i])
	}
	return strings.Join(ls, "\n")
}

func (h *harness) status() string {
	ls := h.m.Lines()
	return strings.TrimSpace(ansi.Strip(ls[len(ls)-1]))
}

func (h *harness) mustContain(subs ...string) {
	h.t.Helper()
	txt := h.text()
	for _, s := range subs {
		if !strings.Contains(txt, s) {
			h.t.Fatalf("screen does not contain %q:\n%s", s, txt)
		}
	}
}

func (h *harness) mustNotContain(subs ...string) {
	h.t.Helper()
	txt := h.text()
	for _, s := range subs {
		if strings.Contains(txt, s) {
			h.t.Fatalf("screen contains %q:\n%s", s, txt)
		}
	}
}

func jsonMarshal(v any) ([]byte, error) { return json.Marshal(v) }

func fileStat(t *testing.T, path string) os.FileMode {
	t.Helper()
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return st.Mode().Perm()
}

func (f *fakeAPI) ImportBackup(ctx context.Context, data []byte, mode string) (cli.ImportResult, error) {
	f.importMode = mode
	return cli.ImportResult{Providers: 2, People: 1, Mode: mode}, f.rec("ImportBackup")
}
