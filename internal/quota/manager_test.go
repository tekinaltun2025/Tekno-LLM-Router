package quota

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/store"
)

var t0 = time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

func num(v float64) *float64 { return &v }

func prov(id, base string) config.Provider {
	return config.Provider{ID: id, Name: id, BaseURL: base, Enabled: true}
}

func testStore(t *testing.T) *store.Store {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	st, err := store.Open(filepath.Join(t.TempDir(), "r.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func testManager(t *testing.T, st *store.Store, cfg *config.Config) *Manager {
	m := NewManager(func() *config.Config { return cfg }, st,
		func(config.Provider) (string, error) { return testKey, nil })
	m.now = func() time.Time { return t0 }
	m.Client.Transport = &fake{t: t} // hiçbir test gerçek ağa çıkamaz
	return m
}

// fixed, m'ye her sorguda *snap döndüren bir kaynak takar.
func fixed(m *Manager, snap *Snapshot) *int {
	calls := new(int)
	m.Register(func(config.Provider) bool { return true }, func(context.Context, config.Provider) Snapshot {
		*calls++
		return *snap
	})
	return calls
}

func TestStateKurallari(t *testing.T) {
	past, future := t0.Add(-time.Minute), t0.Add(time.Hour)
	win := func(scope string, f func(*Window)) Window {
		w := Window{Key: "balance", Scope: scope}
		f(&w)
		return w
	}
	rem := func(v float64) func(*Window) { return func(w *Window) { w.Remaining = num(v) } }
	pct := func(v float64) func(*Window) { return func(w *Window) { w.UsedPercent = num(v) } }
	cases := []struct {
		name    string
		windows []Window
		class   string
		want    State
	}{
		{"pencere yok", nil, "credit", Unknown},
		{"sayı yok", []Window{{Scope: ScopeCredit, Used: num(3)}}, "credit", Unknown},
		{"sıfır kalan", []Window{win(ScopeCredit, rem(0))}, "credit", Empty},
		{"yüzde 100", []Window{win(ScopeCredit, pct(100))}, "credit", Empty},
		{"yüzde 90", []Window{win(ScopeCredit, pct(90))}, "credit", Low},
		{"yüzde 89", []Window{win(ScopeCredit, pct(89))}, "credit", OK},
		{"onda bir", []Window{win(ScopeCredit, func(w *Window) { w.Remaining, w.Limit = num(10), num(100) })}, "credit", Low},
		{"usd 1 altı", []Window{win(ScopeCredit, func(w *Window) { w.Remaining, w.Unit = num(0.5), "usd" })}, "credit", Low},
		{"usd 1 altı ama limitli", []Window{win(ScopeCredit, func(w *Window) { w.Remaining, w.Limit, w.Unit = num(0.5), num(1), "usd" })}, "credit", OK},
		{"boş her zaman kazanır", []Window{win(ScopeCredit, pct(95)), win(ScopeCredit, rem(0))}, "credit", Empty},
		{"sıfırlanma geçmiş", []Window{win(ScopeCredit, func(w *Window) { w.Remaining, w.ResetsAt = num(0), &past })}, "credit", Unknown},
		{"sıfırlanma gelecekte", []Window{win(ScopeCredit, func(w *Window) { w.Remaining, w.ResetsAt = num(0), &future })}, "credit", Empty},
		{"info sayılmaz", []Window{win(ScopeCredit, func(w *Window) { w.Remaining, w.Info = num(0), true })}, "credit", Unknown},
		{"all ücretsizi kapsamaz", []Window{win(ScopeAll, rem(0))}, "free", Unknown},
		{"all aboneliği kapsar", []Window{win(ScopeAll, rem(0))}, "subscription", Empty},
		{"sıfır bakiye ücretsizi engellemez", []Window{win(ScopeCredit, rem(0))}, "free", Unknown},
		{"ücretsiz penceresi", []Window{win(ScopeFree, rem(0))}, "free", Empty},
		{"local etkilenmez", []Window{win(ScopeAll, rem(0))}, "local", Unknown},
	}
	for _, c := range cases {
		cfg := &config.Config{Providers: []config.Provider{prov("a", "https://x.example")}}
		m := testManager(t, testStore(t), cfg)
		fixed(m, &Snapshot{Status: StatusOK, Windows: c.windows})
		m.Refresh(context.Background())
		got, why := m.State("a", c.class)
		if got != c.want {
			t.Errorf("%s: %s, beklenen %s", c.name, got, c.want)
		}
		if (got == Empty || got == Low) != (why != "") {
			t.Errorf("%s: neden %q", c.name, why)
		}
	}
}

func TestBayatlik(t *testing.T) {
	cfg := &config.Config{Providers: []config.Provider{prov("a", "https://x.example")}}
	m := testManager(t, testStore(t), cfg)
	fixed(m, &Snapshot{Status: StatusOK, Windows: []Window{{Scope: ScopeCredit, Remaining: num(0)}},
		FreeModels: []string{"Vendor/Model:FREE"}})
	m.Refresh(context.Background())
	at := func(d time.Duration) (State, bool, bool) {
		m.now = func() time.Time { return t0.Add(d) }
		s, _ := m.State("a", "credit")
		free, known := m.Free("a", "VENDOR/model:free")
		return s, free, known
	}
	if s, free, known := at(30 * time.Minute); s != Empty || !free || !known {
		t.Fatal("30 dk taze olmalı", s, free, known)
	}
	if s, _, _ := at(31 * time.Minute); s != Unknown {
		t.Fatal("31 dk bayat olmalı", s)
	}
	if err := m.SetInterval(60); err != nil {
		t.Fatal(err)
	}
	if s, _, _ := at(3 * time.Hour); s != Empty {
		t.Fatal("3*aralık içinde taze", s)
	}
	if s, _, _ := at(3*time.Hour + time.Minute); s != Unknown {
		t.Fatal("3*aralık sonrası bayat", s)
	}
	if _, _, known := at(25 * time.Hour); known {
		t.Fatal("ücretsiz liste 24 saatte bayatlar")
	}
}

func TestKapaliSilinenVeTasinanSaglayici(t *testing.T) {
	cfg := &config.Config{Providers: []config.Provider{prov("a", "https://x.example")}}
	m := testManager(t, testStore(t), cfg)
	fixed(m, &Snapshot{Status: StatusOK, Windows: []Window{{Scope: ScopeCredit, Remaining: num(0)}}, FreeModels: []string{"m"}})
	m.Refresh(context.Background())
	check := func(name string) {
		s, _ := m.State("a", "credit")
		_, known := m.Free("a", "m")
		_, ok := m.Snapshot("a")
		if s != Unknown || known || ok || len(m.Snapshots()) != 0 {
			t.Fatal(name, s, known, ok)
		}
	}
	cfg.Providers[0].Enabled = false
	check("kapalı")
	cfg.Providers[0] = prov("a", "https://baska.example")
	check("adres değişti")
	cfg.Providers = nil
	check("silinmiş")
}

func TestKaliciKayit(t *testing.T) {
	st := testStore(t)
	cfg := &config.Config{Providers: []config.Provider{prov("a", "https://x.example")}}
	m := testManager(t, st, cfg)
	if m.Interval() != 10 {
		t.Fatal("varsayılan", m.Interval())
	}
	fixed(m, &Snapshot{Status: StatusOK, Windows: []Window{{Scope: ScopeCredit, Remaining: num(0)}}, FreeModels: []string{}})
	m.Refresh(context.Background())
	if err := m.SetInterval(0); err != nil {
		t.Fatal(err)
	}
	m2 := testManager(t, st, cfg)
	if m2.Interval() != 0 {
		t.Fatal("aralık", m2.Interval())
	}
	if s, _ := m2.State("a", "credit"); s != Empty {
		t.Fatal(s)
	}
	if free, known := m2.Free("a", "m"); free || !known {
		t.Fatal("boş liste 'bilinen' kalmalı", free, known)
	}
	snap, ok := m2.Snapshot("a")
	if !ok || snap.ProviderID != "a" || !snap.FetchedAt.Equal(t0) || !snap.FreeAt.Equal(t0) || snap.FreeModels == nil {
		t.Fatalf("%+v", snap)
	}
	snap.Windows[0].Scope = "bozuk"
	if s, _ := m2.State("a", "credit"); s != Empty {
		t.Fatal("kopya döndürülmeli", s)
	}
}

func TestAralikSinirlari(t *testing.T) {
	m := testManager(t, testStore(t), &config.Config{})
	for _, bad := range []int{-1, 1, 4, 1441} {
		if m.SetInterval(bad) == nil {
			t.Error("kabul edilmemeli", bad)
		}
	}
	for _, ok := range []int{0, 5, 1440} {
		if err := m.SetInterval(ok); err != nil || m.Interval() != ok {
			t.Error(ok, err)
		}
	}
}

func TestHataListeyiKorurPencereyiSiler(t *testing.T) {
	cfg := &config.Config{Providers: []config.Provider{prov("a", "https://x.example")}}
	m := testManager(t, testStore(t), cfg)
	snap := Snapshot{Status: StatusOK, Windows: []Window{{Scope: ScopeCredit, Remaining: num(0)}}, FreeModels: []string{"m"}}
	fixed(m, &snap)
	m.Refresh(context.Background())
	m.now = func() time.Time { return t0.Add(time.Hour) }
	snap = Snapshot{Status: StatusError, Windows: []Window{{Scope: ScopeCredit, Remaining: num(0)}}}
	m.Refresh(context.Background())
	got, _ := m.Snapshot("a")
	if got.Status != StatusError || got.Windows != nil || len(got.FreeModels) != 1 || !got.FreeAt.Equal(t0) {
		t.Fatalf("%+v", got)
	}
	if s, _ := m.State("a", "credit"); s != Unknown {
		t.Fatal(s)
	}
}

func TestIptalEskiKaydiKorur(t *testing.T) {
	cfg := &config.Config{Providers: []config.Provider{prov("a", "https://x.example")}}
	m := testManager(t, testStore(t), cfg)
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	m.Register(func(config.Provider) bool { return true }, func(context.Context, config.Provider) Snapshot {
		if calls++; calls == 1 {
			return Snapshot{Status: StatusOK, Windows: []Window{{Scope: ScopeCredit, Remaining: num(0)}}}
		}
		cancel()
		return Snapshot{Status: StatusError}
	})
	m.Refresh(ctx)
	m.Invalidate()
	m.Refresh(ctx)
	if s, _ := m.State("a", "credit"); calls != 2 || s != Empty {
		t.Fatal(s)
	}
}

func TestGeriCekilme(t *testing.T) {
	cfg := &config.Config{Providers: []config.Provider{prov("a", "https://x.example")}}
	m := testManager(t, testStore(t), cfg)
	calls := fixed(m, &Snapshot{Status: StatusError})
	ctx := context.Background()
	for range 5 {
		m.poll(ctx, false)
	}
	if *calls != 3 {
		t.Fatal("3 hatadan sonra beklemeli", *calls)
	}
	m.Invalidate()
	m.Refresh(ctx)
	if *calls != 4 {
		t.Fatal("Refresh her zaman sorar", *calls)
	}
	m.now = func() time.Time { return t0.Add(time.Hour) }
	m.poll(ctx, false)
	m.poll(ctx, false)
	if *calls != 5 {
		t.Fatal("saatte bir", *calls)
	}
}

func TestRunAcilistaSorar(t *testing.T) {
	cfg := &config.Config{Providers: []config.Provider{prov("a", "https://x.example")}}
	m := testManager(t, testStore(t), cfg)
	m.startDelay = time.Millisecond
	m.now = time.Now // Run gerçek saatle zamanlar
	polled := make(chan struct{}, 10)
	m.Register(func(config.Provider) bool { return true }, func(context.Context, config.Provider) Snapshot {
		polled <- struct{}{}
		return Snapshot{Status: StatusOK}
	})
	if err := m.SetInterval(0); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	select {
	case <-polled:
		t.Fatal("kapalıyken sormamalı")
	case <-time.After(50 * time.Millisecond):
	}
	if err := m.SetInterval(5); err != nil {
		t.Fatal(err)
	}
	select {
	case <-polled:
	case <-time.After(2 * time.Second):
		t.Fatal("aralık açılınca sormalı")
	}
	select {
	case <-polled:
		t.Fatal("aralık dolmadan yeniden sormamalı")
	case <-time.After(50 * time.Millisecond):
	}
	cancel()
	<-done
	if m.LastRun().IsZero() {
		t.Fatal("LastRun")
	}
}

func TestGelecekTarihBayat(t *testing.T) {
	cfg := &config.Config{Providers: []config.Provider{prov("a", "https://x.example")}}
	m := testManager(t, testStore(t), cfg)
	fixed(m, &Snapshot{Status: StatusOK, Windows: []Window{{Scope: ScopeAll, Remaining: num(0)}}, FreeModels: []string{"m"}})
	m.Refresh(context.Background())
	m.now = func() time.Time { return t0.Add(-time.Second) }
	s, _ := m.State("a", "credit")
	if _, known := m.Free("a", "m"); s != Unknown || known {
		t.Fatal(s, known)
	}
}

func TestSupports(t *testing.T) {
	m := testManager(t, testStore(t), &config.Config{})
	if !m.Supports(prov("a", "https://api.z.ai/api/paas/v4")) || m.Supports(prov("b", "https://x.example")) {
		t.Fatal("yerleşik")
	}
	fixed(m, &Snapshot{})
	if !m.Supports(prov("b", "https://x.example")) {
		t.Fatal("kayıtlı kaynak")
	}
}

// gate: her sorgu entered'a haber verir ve release bekler (ya da ctx iptali).
func gate(t *testing.T) (m *Manager, entered, release chan struct{}, calls func() int) {
	cfg := &config.Config{Providers: []config.Provider{prov("a", "https://x.example")}}
	m = testManager(t, testStore(t), cfg)
	entered, release = make(chan struct{}, 20), make(chan struct{})
	var mu sync.Mutex
	n := 0
	m.Register(func(config.Provider) bool { return true }, func(ctx context.Context, _ config.Provider) Snapshot {
		mu.Lock()
		n++
		mu.Unlock()
		entered <- struct{}{}
		select {
		case <-release:
		case <-ctx.Done():
		}
		return Snapshot{Status: StatusOK}
	})
	return m, entered, release, func() int { mu.Lock(); defer mu.Unlock(); return n }
}

func refreshAsync(m *Manager, ctx context.Context) chan struct{} {
	done := make(chan struct{})
	go func() { m.Refresh(ctx); close(done) }()
	return done
}

func wait(t *testing.T, c chan struct{}) {
	t.Helper()
	select {
	case <-c:
	case <-time.After(2 * time.Second):
		t.Fatal("zaman aşımı")
	}
}

func TestRefreshSurenTuraKatilir(t *testing.T) {
	m, entered, release, calls := gate(t)
	ctx := context.Background()
	done := []chan struct{}{refreshAsync(m, ctx)}
	wait(t, entered)
	for range 4 {
		done = append(done, refreshAsync(m, ctx))
	}
	// Bekleyen, kendi ctx'i bitince döner.
	short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	wait(t, refreshAsync(m, short))
	close(release)
	for _, d := range done {
		wait(t, d)
	}
	if calls() != 1 {
		t.Fatal("tek tur olmalı", calls())
	}
	m.now = func() time.Time { return t0.Add(9 * time.Second) }
	m.Refresh(ctx)
	if calls() != 1 {
		t.Fatal("10 sn içinde yinelenmez", calls())
	}
	m.Invalidate()
	m.Refresh(ctx)
	if calls() != 2 {
		t.Fatal("değişiklik atlamayı geçersiz kılar", calls())
	}
	m.now = func() time.Time { return t0.Add(19 * time.Second) }
	m.Refresh(ctx)
	if calls() != 3 {
		t.Fatal("10 sn sonra sorulur", calls())
	}
}

func TestDegisiklikSurenTuruYetersizKilar(t *testing.T) {
	m, entered, release, calls := gate(t)
	first := refreshAsync(m, context.Background())
	wait(t, entered)
	m.Invalidate() // süren tur eski anahtarla başladı
	second := refreshAsync(m, context.Background())
	release <- struct{}{}
	wait(t, first)
	wait(t, entered)
	release <- struct{}{}
	wait(t, second)
	if calls() != 2 {
		t.Fatal(calls())
	}
}

func TestIptalEdilenTuraKatilanYenidenSorar(t *testing.T) {
	m, entered, release, calls := gate(t)
	ctx, cancel := context.WithCancel(context.Background())
	first := refreshAsync(m, ctx)
	wait(t, entered)
	second := refreshAsync(m, context.Background())
	time.Sleep(20 * time.Millisecond)
	cancel()
	wait(t, first)
	wait(t, entered)
	close(release)
	wait(t, second)
	if _, ok := m.Snapshot("a"); !ok || calls() != 2 {
		t.Fatal(ok, calls())
	}
}
