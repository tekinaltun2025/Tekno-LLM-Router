package quota

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
)

const testKey = "sk-test-gizli-anahtar"

type fakeRes struct {
	code int
	body string
	err  error
}

// fake, ağ yerine geçer; listede olmayan her adres test hatasıdır.
type fake struct {
	t    *testing.T
	res  map[string]fakeRes
	mu   sync.Mutex
	auth map[string]string
}

func (f *fake) RoundTrip(r *http.Request) (*http.Response, error) {
	url := r.URL.String()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.auth == nil {
		f.auth = map[string]string{}
	}
	f.auth[url] = r.Header.Get("Authorization")
	res, ok := f.res[url]
	if !ok {
		f.t.Errorf("beklenmeyen adres: %s", url)
		return nil, errors.New("yok")
	}
	if res.err != nil {
		return nil, res.err
	}
	return &http.Response{StatusCode: res.code, Header: http.Header{}, Request: r,
		Body: io.NopCloser(strings.NewReader(res.body))}, nil
}

func ok(body string) fakeRes { return fakeRes{code: 200, body: body} }

func run(t *testing.T, base string, res map[string]fakeRes) (*Manager, *fake, Snapshot) {
	t.Helper()
	m := testManager(t, testStore(t), &config.Config{Providers: []config.Provider{prov("p", base)}})
	f := &fake{t: t, res: res}
	m.Client.Transport = f
	m.Refresh(context.Background())
	snap, found := m.Snapshot("p")
	if !found {
		t.Fatal("kayıt yok")
	}
	b, _ := json.Marshal(snap)
	if strings.Contains(string(b), testKey) {
		t.Fatalf("anahtar sızdı: %s", b)
	}
	for _, w := range snap.Windows {
		if w.Scope != ScopeAll && w.Scope != ScopeFree {
			t.Errorf("hesap genelindeki pencere ScopeAll olmalı: %+v", w)
		}
	}
	return m, f, snap
}

func wantState(t *testing.T, m *Manager, class string, want State) {
	t.Helper()
	if got, _ := m.State("p", class); got != want {
		t.Errorf("%s: %s, beklenen %s", class, got, want)
	}
}

func wantAuth(t *testing.T, f *fake, url, want string) {
	t.Helper()
	if got, called := f.auth[url]; !called || got != want {
		t.Errorf("%s: Authorization %q (çağrı %v), beklenen %q", url, got, called, want)
	}
}

const (
	orKey     = "https://openrouter.ai/api/v1/key"
	orCredits = "https://openrouter.ai/api/v1/credits"
	orModels  = "https://openrouter.ai/api/v1/models"
	orList    = `{"data":[{"id":"A/b:free"},{"id":"a/paid"},{"id":"openrouter/free"}]}`
)

func TestOpenRouter(t *testing.T) {
	m, f, snap := run(t, "https://openrouter.ai/api/v1", map[string]fakeRes{
		orKey:     ok(`{"data":{"limit":null,"limit_remaining":null,"free_model_daily_requests":{"used":5,"limit":50,"remaining":45}}}`),
		orCredits: ok(`{"data":{"total_credits":10,"total_usage":10}}`),
		orModels:  ok(orList),
	})
	if snap.Status != StatusOK || len(snap.Windows) != 2 {
		t.Fatalf("%+v", snap)
	}
	wantState(t, m, "credit", Empty)
	wantState(t, m, "free", OK)
	wantState(t, m, "subscription", Empty)
	if free := snap.Windows[0]; free.Scope != ScopeFree || !free.ResetsAt.Equal(time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("%+v", free)
	}
	if !slices.Equal(snap.FreeModels, []string{"a/b:free", "openrouter/free"}) {
		t.Error(snap.FreeModels)
	}
	wantAuth(t, f, orKey, "Bearer "+testKey)
	wantAuth(t, f, orModels, "")
}

func TestOpenRouterAnahtarLimitiVeCreditsYasak(t *testing.T) {
	m, _, snap := run(t, "https://openrouter.ai/api/v1", map[string]fakeRes{
		orKey:     ok(`{"data":{"limit":20,"limit_remaining":1,"limit_reset":"monthly"}}`),
		orCredits: {code: 403},
		orModels:  ok(orList),
	})
	if snap.Status != StatusOK || len(snap.Windows) != 1 || snap.Windows[0].Key != "month" {
		t.Fatalf("%+v", snap)
	}
	wantState(t, m, "credit", Low)
}

func TestOpenRouterHatalar(t *testing.T) {
	for _, c := range []struct {
		res    fakeRes
		status string
	}{
		{fakeRes{code: 401, body: `{"error":"` + testKey + `"}`}, StatusLogin},
		{ok(`{"baska":1}`), StatusError},
		{ok(`<html>`), StatusError},
		{ok(`{"data":{"limit_remaining":"` + strings.Repeat("x", 2<<20) + `"}}`), StatusError},
		{fakeRes{code: 302}, StatusError},
		{fakeRes{err: errors.New("dial: " + testKey)}, StatusError},
	} {
		m, _, snap := run(t, "https://openrouter.ai/api/v1", map[string]fakeRes{orKey: c.res, orModels: ok(orList)})
		if snap.Status != c.status || snap.Windows != nil || snap.Note == "" || len(snap.FreeModels) == 0 {
			t.Fatalf("%s: %+v", c.status, snap)
		}
		wantState(t, m, "credit", Unknown)
	}
}

func TestAnahtarYok(t *testing.T) {
	m := testManager(t, testStore(t), &config.Config{Providers: []config.Provider{prov("p", "https://openrouter.ai/api/v1")}})
	m.secret = func(config.Provider) (string, error) { return "", nil }
	m.Client.Transport = &fake{t: t, res: map[string]fakeRes{orModels: ok(orList)}}
	for range 5 {
		m.poll(context.Background(), false)
	}
	snap, _ := m.Snapshot("p")
	if snap.Status != StatusLogin || len(snap.FreeModels) == 0 || m.records["p"].fails != 0 {
		t.Fatalf("%+v", snap)
	}
}

func TestDesteklenmeyen(t *testing.T) {
	m := testManager(t, testStore(t), &config.Config{Providers: []config.Provider{prov("p", "https://api.groq.com/openai/v1")}})
	m.Refresh(context.Background())
	if len(m.Snapshots()) != 0 {
		t.Fatal(m.Snapshots())
	}
}

const (
	kiloBal    = "https://api.kilo.ai/api/profile/balance"
	kiloModels = "https://ai-gateway.kilo.ai/api/v1/models"
)

func TestKilo(t *testing.T) {
	list := ok(`{"data":[{"id":"kilo-auto/Free","isFree":true},{"id":"x/y","isFree":false}]}`)
	m, f, snap := run(t, "https://ai-gateway.kilo.ai/api/v1", map[string]fakeRes{
		kiloBal: ok(`{"balance":12.5,"isDepleted":false}`), kiloModels: list})
	wantState(t, m, "credit", OK)
	wantState(t, m, "free", Unknown)
	wantAuth(t, f, kiloBal, "Bearer "+testKey)
	wantAuth(t, f, kiloModels, "")
	if !slices.Equal(snap.FreeModels, []string{"kilo-auto/free"}) {
		t.Error(snap.FreeModels)
	}

	m, _, _ = run(t, "https://api.kilo.ai/api/gateway", map[string]fakeRes{
		kiloBal: ok(`{"balance":0.2,"isDepleted":true}`), kiloModels: list})
	wantState(t, m, "credit", Empty)

	_, _, snap = run(t, "https://api.kilo.ai/api/gateway", map[string]fakeRes{kiloBal: {code: 403}, kiloModels: list})
	if snap.Status != StatusLogin || snap.Windows != nil || len(snap.FreeModels) != 1 {
		t.Fatalf("%+v", snap)
	}

	m, _, snap = run(t, "https://api.kilo.ai/api/gateway", map[string]fakeRes{
		kiloBal: ok(`{"kredi":0}`), kiloModels: ok(`{"data":[{"id":"x/y:free"}]}`)})
	if snap.Status != StatusError || snap.FreeModels != nil {
		t.Fatalf("%+v", snap)
	}
	wantState(t, m, "credit", Unknown)
}

const (
	trUsage   = "https://api.tokenrouter.com/api/usage/token/"
	trPricing = "https://api.tokenrouter.com/api/pricing"
)

func TestTokenRouter(t *testing.T) {
	prices := ok(`{"data":[{"model_name":"A:free","model_ratio":0,"model_price":0},
		{"model_name":"b","model_ratio":0,"model_price":0.01},{"model_name":"c","model_ratio":1,"model_price":0}]}`)
	m, f, snap := run(t, "https://api.tokenrouter.com/v1", map[string]fakeRes{
		trUsage:   ok(`{"code":true,"message":"ok","data":{"total_granted":1500000,"total_used":500000,"total_available":1000000,"unlimited_quota":false}}`),
		trPricing: prices})
	if len(snap.Windows) != 1 || *snap.Windows[0].Remaining != 2 || *snap.Windows[0].Used != 1 || snap.Windows[0].Limit != nil {
		t.Fatalf("%+v", snap)
	}
	wantState(t, m, "credit", OK)
	wantAuth(t, f, trUsage, "Bearer "+testKey)
	wantAuth(t, f, trPricing, "")
	if !slices.Equal(snap.FreeModels, []string{"a:free"}) {
		t.Error(snap.FreeModels)
	}

	m, _, snap = run(t, "https://www.tokenrouter.com/v1", map[string]fakeRes{
		trUsage:   ok(`{"code":true,"data":{"total_available":0,"unlimited_quota":true}}`),
		trPricing: ok(`{"data":[{"model_name":"a","ratio":0}]}`)})
	if snap.Status != StatusOK || snap.Windows != nil || snap.FreeModels != nil {
		t.Fatalf("%+v", snap)
	}
	wantState(t, m, "credit", Unknown)

	for _, body := range []string{
		`{"code":false,"message":"x","data":{"total_available":0,"unlimited_quota":false}}`,
		`{"success":false,"message":"x"}`,
		`{"code":true,"data":{"total_available":0}}`,
		`{"code":true,"data":{"unlimited_quota":false}}`,
	} {
		m, _, snap = run(t, "https://api.tokenrouter.com/v1", map[string]fakeRes{trUsage: ok(body), trPricing: prices})
		if snap.Status != StatusError {
			t.Fatalf("%s: %+v", body, snap)
		}
		wantState(t, m, "credit", Unknown)
	}

	_, _, snap = run(t, "https://api.tokenrouter.com/v1", map[string]fakeRes{trUsage: {code: 401}, trPricing: {code: 500}})
	if snap.Status != StatusLogin || snap.FreeModels != nil {
		t.Fatalf("%+v", snap)
	}
}

const (
	ccV1     = "https://api.commandcode.ai/v1/billing/credits"
	ccAlpha  = "https://api.commandcode.ai/alpha/billing/credits"
	ccModels = "https://api.commandcode.ai/provider/v1/models"
)

func TestCommandCode(t *testing.T) {
	models := ok(`{"data":[{"id":"stealth/X:free"},{"id":"paid"}]}`)
	future := t0.Add(time.Hour)
	body := func(purchased string) string {
		return `{"credits":{"monthlyCredits":5,"purchasedCredits":` + purchased + `,"freeCredits":0},
		"windowLimits":{"fiveHour":{"used":10,"cap":10,"resetAt":` + jsonMillis(future) + `},"weekly":{"used":1,"cap":100,"resetAt":0}}}`
	}
	m, f, snap := run(t, "https://api.commandcode.ai/provider/v1", map[string]fakeRes{ccV1: ok(body("0")), ccModels: models})
	if len(snap.Windows) != 3 || !snap.Windows[1].ResetsAt.Equal(future) || snap.Windows[2].ResetsAt != nil {
		t.Fatalf("%+v", snap)
	}
	wantState(t, m, "subscription", Empty)
	wantState(t, m, "free", Unknown)
	wantState(t, m, "credit", Empty)
	wantAuth(t, f, ccV1, "Bearer "+testKey)
	if !slices.Equal(snap.FreeModels, []string{"stealth/x:free"}) {
		t.Error(snap.FreeModels)
	}

	// Satın alınmış kredi varsa pencereler yalnız bilgi amaçlıdır.
	m, _, _ = run(t, "https://api.commandcode.ai/provider/v1", map[string]fakeRes{ccV1: ok(body("3")), ccModels: models})
	wantState(t, m, "subscription", OK)

	// /v1 tanınmazsa /alpha, "data" sarmalı ile.
	m, _, _ = run(t, "https://api.commandcode.ai/provider/v1", map[string]fakeRes{
		ccV1:     ok(`{"ok":true}`),
		ccAlpha:  ok(`{"data":{"credits":{"monthlyCredits":0,"purchasedCredits":0,"freeCredits":0}}}`),
		ccModels: models})
	wantState(t, m, "subscription", Empty)

	// resetAt 0 = açık pencere yok: dolu görünse de engellemez.
	m, _, _ = run(t, "https://api.commandcode.ai/provider/v1", map[string]fakeRes{
		ccV1:     ok(`{"credits":{"monthlyCredits":5,"purchasedCredits":0},"windowLimits":{"fiveHour":{"used":10,"cap":10,"resetAt":0}}}`),
		ccModels: models})
	wantState(t, m, "subscription", OK)

	// Eksik alan sıfır sayılmaz.
	m, _, snap = run(t, "https://api.commandcode.ai/provider/v1", map[string]fakeRes{
		ccV1:     {code: 404},
		ccAlpha:  ok(`{"credits":{"monthlyCredits":0},"windowLimits":{"fiveHour":{"used":3}}}`),
		ccModels: models})
	if snap.Status != StatusError {
		t.Fatalf("%+v", snap)
	}
	wantState(t, m, "subscription", Unknown)

	_, _, snap = run(t, "https://api.commandcode.ai/provider/v1", map[string]fakeRes{
		ccV1: {code: 401}, ccAlpha: {code: 404}, ccModels: {code: 401}})
	if snap.Status != StatusLogin || snap.FreeModels != nil {
		t.Fatalf("%+v", snap)
	}
}

func jsonMillis(t time.Time) string {
	b, _ := json.Marshal(t.UnixMilli())
	return string(b)
}

const (
	zaiBalance = "https://api.z.ai/api/biz/account/query-customer-account-report"
	zaiLimits  = "https://api.z.ai/api/monitor/usage/quota/limit"
)

func TestZaiBakiye(t *testing.T) {
	m, f, snap := run(t, "https://api.z.ai/api/paas/v4", map[string]fakeRes{
		zaiBalance: ok(`{"code":200,"success":true,"data":{"availableBalance":0,"balance":7}}`)})
	wantState(t, m, "credit", OK) // availableBalance 0 olsa da balance 7
	wantState(t, m, "free", Unknown)
	wantAuth(t, f, zaiBalance, testKey)
	if free, known := m.Free("p", "GLM-4.7-Flash"); !free || !known || len(snap.FreeModels) != 3 {
		t.Error(free, known, snap.FreeModels)
	}

	for data, want := range map[string]State{
		`{"balance":7}`:                         OK,
		`{"availableBalance":5,"balance":0}`:    OK,
		`{"availableBalance":0,"balance":0}`:    Empty,
		`{"availableBalance":null,"balance":0}`: Empty,
		`{"availableBalance":-1}`:               Empty,
	} {
		m, _, _ = run(t, "https://api.z.ai/api/paas/v4", map[string]fakeRes{zaiBalance: ok(`{"code":200,"data":` + data + `}`)})
		wantState(t, m, "credit", want)
		wantState(t, m, "subscription", want)
	}

	for body, status := range map[string]string{
		`{"code":401,"msg":"` + testKey + `","success":false}`:   StatusLogin,
		`{"code":500,"success":false,"data":{"balance":0}}`:      StatusError,
		`{"code":200,"success":true,"data":{"frozenBalance":0}}`: StatusError,
		`{"code":200,"success":true}`:                            StatusError,
	} {
		m, _, snap = run(t, "https://api.z.ai/api/paas/v4", map[string]fakeRes{zaiBalance: ok(body)})
		if snap.Status != status {
			t.Fatalf("%s: %+v", body, snap)
		}
		wantState(t, m, "credit", Unknown)
	}
}

func TestZaiKodlamaPlani(t *testing.T) {
	m, f, snap := run(t, "https://api.z.ai/api/coding/paas/v4", map[string]fakeRes{
		zaiLimits: ok(`{"code":200,"success":true,"data":{"limits":[
			{"type":"TOKENS_LIMIT","unit":3,"number":5,"percentage":95},
			{"type":"TOKENS_LIMIT","unit":6,"number":1,"percentage":10},
			{"type":"TIME_LIMIT","percentage":100,"currentValue":100,"usage":100}]}}`)})
	if len(snap.Windows) != 3 || snap.Windows[0].Key != "five_hour" || snap.Windows[1].Key != "week" || !snap.Windows[2].Info {
		t.Fatalf("%+v", snap.Windows)
	}
	wantState(t, m, "subscription", Low)
	wantState(t, m, "credit", Low)
	wantAuth(t, f, zaiLimits, testKey)

	_, _, snap = run(t, "https://api.z.ai/api/coding/paas/v4", map[string]fakeRes{
		zaiLimits: ok(`{"code":200,"data":{"limits":[{"type":"TOKENS_LIMIT"}]}}`)})
	if snap.Status != StatusError {
		t.Fatalf("%+v", snap)
	}
}

func TestCommandCodeHepsiSifir(t *testing.T) {
	for _, billing := range []string{"", "credit", "subscription"} {
		p := prov("p", "https://api.commandcode.ai/provider/v1")
		p.Billing = billing
		m := testManager(t, testStore(t), &config.Config{Providers: []config.Provider{p}})
		m.Client.Transport = &fake{t: t, res: map[string]fakeRes{
			ccV1: ok(`{"credits":{"monthlyCredits":0,"purchasedCredits":0,"freeCredits":0},
				"windowLimits":{"fiveHour":{"used":10,"cap":10},"weekly":{"used":100,"cap":100}}}`),
			ccModels: ok(`{"data":[{"id":"a:free"}]}`)}}
		m.Refresh(context.Background())
		wantState(t, m, "subscription", Empty)
		wantState(t, m, "credit", Empty)
		wantState(t, m, "free", Unknown)
	}
}

func TestCommandCodePencereEngeli(t *testing.T) {
	full := `"windowLimits":{"fiveHour":{"used":10,"cap":10}}`
	for _, c := range []struct {
		name, body string
		want       State
	}{
		{"purchased yok", `{"credits":{"monthlyCredits":5},` + full + `}`, Unknown},
		{"purchased null", `{"credits":{"monthlyCredits":5,"purchasedCredits":null},` + full + `}`, Unknown},
		{"credits yok", `{` + full + `}`, Unknown},
		{"ücretsiz kredi var", `{"credits":{"monthlyCredits":0,"purchasedCredits":0,"freeCredits":3},` + full + `}`, OK},
		{"satın alınan yok", `{"credits":{"monthlyCredits":5,"purchasedCredits":0},` + full + `}`, Empty},
		{"pencere üstte, kredi data içinde", `{"data":{"credits":{"monthlyCredits":5,"purchasedCredits":3}},` + full + `}`, OK},
		{"kredi üstte, pencere data içinde", `{"credits":{"monthlyCredits":5,"purchasedCredits":0},"data":{` + full + `}}`, Empty},
		{"freeCredits bilinmiyor, toplam sıfır", `{"credits":{"monthlyCredits":0,"purchasedCredits":0}}`, Unknown},
		{"monthly bilinmiyor", `{"credits":{"purchasedCredits":0,"freeCredits":0}}`, Unknown},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, _, _ := run(t, "https://api.commandcode.ai/provider/v1", map[string]fakeRes{
				ccV1: ok(c.body), ccAlpha: {code: 404}, ccModels: {code: 404}})
			wantState(t, m, "subscription", c.want)
		})
	}
}
