package e2e

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/tekinaltun/llm-router/internal/cli"
	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/tui"
)

// newTUIDriver, gerçek yönetim sunucusu ve gerçek cli.Client ile modeli terminalsiz sürer.
func newTUIDriver(t *testing.T, f *cliFix, w, h int) (*tui.Driver, *cli.Client) {
	t.Helper()
	c := cli.NewClient(f.ts.URL, nil)
	c.Reauth = func(ctx context.Context) error {
		res, err := c.LoginPassword(ctx, f.password)
		if err != nil {
			return err
		}
		c.SetSession(res.Cookie, res.CSRF)
		return nil
	}
	res, err := c.LoginPassword(context.Background(), f.password)
	if err != nil {
		t.Fatal(err)
	}
	c.SetSession(res.Cookie, res.CSRF)
	me, err := c.Me(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	d := tui.NewDriver(context.Background(), tui.Options{API: c, Version: "test", BaseURL: f.ts.URL, Lang: "en", LangFixed: true,
		Me: me, LoginMethod: "password"}, w, h)
	d.Start()
	return d, c
}

func waitText(t *testing.T, d *tui.Driver, what string, subs ...string) {
	t.Helper()
	ok := d.Wait(func(txt string) bool {
		for _, s := range subs {
			if !strings.Contains(txt, s) {
				return false
			}
		}
		return true
	}, 5*time.Second)
	if !ok {
		t.Fatalf("%s: screen never contained %q:\n%s", what, subs, d.Text())
	}
}

func TestTUICreateKeyVisibleViaAdminAPI(t *testing.T) {
	f := newCLIFix(t, true)
	d, c := newTUIDriver(t, f, 120, 35)
	d.Press("2")
	waitText(t, d, "keys tab", "master")
	d.Press("n")
	for i := 0; i < 5; i++ {
		d.Press("backspace")
	}
	d.Type("tui-anahtari")
	d.Press("enter")
	waitText(t, d, "created key dialog", "New key: tui-anahtari", "copy")
	// sunucuda gerçekten oluştu; tam metin pencerede bir kez gösterildi
	people, err := c.People(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range people {
		if p.Name == "tui-anahtari" {
			found = true
		}
	}
	if !found {
		t.Fatalf("key not created on the server: %+v", people)
	}
	d.Press("esc")
	waitText(t, d, "list refresh", "tui-anahtari")
	// duraklat → sunucuda duraklatılmış; sil → yok
	d.Press("end")
	d.Press("space")
	waitText(t, d, "pause", "paused")
	people, _ = c.People(context.Background())
	for _, p := range people {
		if p.Name == "tui-anahtari" && !p.Disabled {
			t.Fatal("key not paused on the server")
		}
	}
	d.Press("d", "y")
	waitText(t, d, "delete", "Key deleted")
	people, _ = c.People(context.Background())
	for _, p := range people {
		if p.Name == "tui-anahtari" {
			t.Fatal("key not deleted on the server")
		}
	}
	// master duraklatma: sunucu reddi durum satırına düşer
	d.Press("home", "space")
	waitText(t, d, "master refusal", "master")
	if txt := d.Text(); !strings.Contains(txt, "✗") {
		t.Fatalf("expected an error on the status line:\n%s", txt)
	}
}

func TestTUILiveUpdatesFromOutside(t *testing.T) {
	f := newCLIFix(t, true)
	d, c := newTUIDriver(t, f, 120, 35)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d.Subscribe(ctx)

	// anahtarlar sekmesi: tarayıcı/CLI'dan eklenen anahtar kendiliğinden görünür
	d.Press("2")
	waitText(t, d, "keys", "master")
	if _, err := c.CreatePerson(context.Background(), "disaridan-eklenen"); err != nil {
		t.Fatal(err)
	}
	waitText(t, d, "live key", "disaridan-eklenen")

	// pano: istek geldikçe sayaçlar güncellenir
	d.Press("1")
	f.seedRequests(2)
	waitText(t, d, "dashboard request", "fake-cheap")

	// sağlayıcılar: yapılandırma değişince (config olayı) görünüm güncellenir
	d.Press("3")
	waitText(t, d, "providers", "Fake OpenAI")
	if err := c.SetProviderEnabled(context.Background(), "fake-openai", false); err != nil {
		t.Fatal(err)
	}
	waitText(t, d, "provider toggled elsewhere", "Fake OpenAI")
	ok := d.Wait(func(txt string) bool {
		for _, l := range strings.Split(txt, "\n") {
			if strings.Contains(l, "Fake OpenAI") && strings.Contains(l, "○") {
				return true
			}
		}
		return false
	}, 5*time.Second)
	if !ok {
		t.Fatalf("provider switch not reflected:\n%s", d.Text())
	}

	if err := c.SetProviderEnabled(context.Background(), "fake-openai", true); err != nil {
		t.Fatal(err)
	}
	// istekler: canlı kayıt en üste eklenir
	d.Press("5")
	waitText(t, d, "requests", "records")
	f.seedRequests(1)
	ok = d.Wait(func(txt string) bool { return strings.Contains(txt, "3 records") || strings.Contains(txt, "4 records") }, 5*time.Second)
	if !ok {
		t.Fatalf("live request not shown:\n%s", d.Text())
	}
}

func TestTUIRoutingSaveRoundTrip(t *testing.T) {
	f := newCLIFix(t, true)
	// bilinmeyen alanlar sunucuda zaten var: varsayılan kalite, kurallar
	if err := f.h.app.Update(func(c *config.Config) error {
		c.Routing.Routes = []config.CustomRoute{{Name: "Hızlı Yol", Mode: "round_robin", Models: []string{"fake-cheap"}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	d, c := newTUIDriver(t, f, 120, 35)
	d.Press("4")
	waitText(t, d, "routing", "Hızlı Yol", "Default quality")
	before, _ := c.Routing(context.Background())

	d.Press("n")
	d.Type("Deneme Yolu")
	d.Press("enter")
	waitText(t, d, "draft", "unsaved changes", "Deneme Yolu")
	// sunucuya henüz bir şey gitmedi
	mid, _ := c.Routing(context.Background())
	if len(mid.Routes) != len(before.Routes) {
		t.Fatalf("draft leaked to the server: %+v", mid.Routes)
	}
	d.Press("enter") // modellere geç
	d.Press("a")
	waitText(t, d, "picker", "Add model")
	d.Type("fake-alt")
	d.Press("enter")
	d.Press("a")
	d.Type("fake-cheap")
	d.Press("enter")
	d.Press("shift+up") // sırayı değiştir: cheap, alt
	d.Press("esc", "s")
	waitText(t, d, "saved", "Routing saved")

	after, err := c.Routing(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Routes) != 2 {
		t.Fatalf("routes after save: %+v", after.Routes)
	}
	var got cli.Route
	for _, r := range after.Routes {
		if r.Name == "Deneme Yolu" {
			got = r
		}
	}
	if strings.Join(got.Models, ",") != "fake-cheap,fake-alt" {
		t.Fatalf("saved models/order: %+v", got)
	}
	if got.Mode != "fallback" && got.Mode != "" {
		t.Fatalf("mode: %q", got.Mode)
	}
	if after.DefaultTier != before.DefaultTier {
		t.Fatalf("default tier changed: %q -> %q", before.DefaultTier, after.DefaultTier)
	}
	for _, r := range after.Routes {
		if r.Name == "Hızlı Yol" && (r.Mode != "round_robin" || len(r.Models) != 1) {
			t.Fatalf("untouched route damaged: %+v", r)
		}
	}
	// taslak temiz, işaret yok
	if txt := d.Text(); strings.Contains(txt, "unsaved changes") || strings.Contains(txt, "Routing*") {
		t.Fatalf("draft marker left after save:\n%s", txt)
	}
	// kaydedilen sunucuda gerçekten kalıcı (yapılandırma)
	cfg := f.h.app.Config()
	found := false
	for _, r := range cfg.Routing.Routes {
		if r.Name == "Deneme Yolu" {
			found = true
		}
	}
	if !found {
		t.Fatal("route not in the server config")
	}
}

func TestTUISettingsLanguageAndSharing(t *testing.T) {
	f := newCLIFix(t, true)
	d, _ := newTUIDriver(t, f, 120, 35)
	d.Press("6")
	waitText(t, d, "settings", "Language", "English (en)", "About")
	d.Press("enter") // en → tr
	waitText(t, d, "tr switch", "Ayarlar", "Türkçe (tr)", "Hakkında")
	if f.h.app.Config().Language != "tr" {
		t.Fatalf("language not saved on the server: %q", f.h.app.Config().Language)
	}
}

// `llm-router tui` komutu: terminal yoksa 2 ile çıkar; varsa girişten sonra tui'yi çağırır.
func TestCLITUICommandWiring(t *testing.T) {
	f := newCLIFix(t, true)
	called := 0
	var got cli.TUIParams
	hook := func(e *cli.Env) {
		e.TUI = func(ctx context.Context, p cli.TUIParams) error {
			called++
			got = p
			// oturum açık olmalı: bir istek çalışır
			if _, err := p.Client.Me(ctx); err != nil {
				return err
			}
			return nil
		}
	}
	// terminal değil: tek satırlık hata, çıkış 2, tui çağrılmaz
	code, out, errb := f.runWith(hook, "tui")
	if code != 2 || called != 0 || !strings.Contains(errb, "needs an interactive terminal") {
		t.Fatalf("non-terminal: code=%d called=%d out=%q err=%q", code, called, out, errb)
	}
	if strings.Count(strings.TrimSpace(errb), "\n") > 1 { // hata + "yardım için" satırı
		t.Fatalf("error must be short: %q", errb)
	}
	// terminal: giriş yapılır, parametreler doğru, parola istemi kapalı
	code, _, errb = f.runWith(func(e *cli.Env) {
		hook(e)
		e.StdinIsTerminal, e.StdoutIsTerminal, e.Width = true, true, 100
		e.ReadPassword = func() (string, error) {
			t.Error("password prompt must never be used for tui with a token file")
			return "", nil
		}
	}, "tui")
	if code != 0 || called != 1 {
		t.Fatalf("tui: code=%d called=%d err=%q", code, called, errb)
	}
	if got.LoginMethod != "token" || got.BaseURL != f.ts.URL || got.Client == nil || got.Me.Version == "" || !got.LangFixed || got.Lang != "en" {
		t.Fatalf("params: %+v", got)
	}
	// tui hatası çıkış koduna yansır
	code, _, errb = f.runWith(func(e *cli.Env) {
		e.StdinIsTerminal, e.StdoutIsTerminal = true, true
		e.TUI = func(ctx context.Context, p cli.TUIParams) error { return &cli.APIError{Status: 500, Message: "boom"} }
	}, "tui")
	if code != 1 || !strings.Contains(errb, "boom") {
		t.Fatalf("tui error: code=%d %q", code, errb)
	}
}

func TestCLITUIServerUnreachableAndPasswordPromptDisabled(t *testing.T) {
	f := newCLIFix(t, false) // jeton dosyası yok
	called := false
	code, _, errb := f.runWith(func(e *cli.Env) {
		e.StdinIsTerminal, e.StdoutIsTerminal = true, true
		e.TUI = func(ctx context.Context, p cli.TUIParams) error { called = true; return nil }
		e.ReadPassword = func() (string, error) { return f.password, nil }
	}, "tui")
	if code != 0 || !called {
		t.Fatalf("password login before the TUI: code=%d called=%v %q", code, called, errb)
	}
	// TUI açıkken yeniden girişte parola istemi çalışmaz
	called = false
	var reauthErr error
	code, _, _ = f.runWith(func(e *cli.Env) {
		e.StdinIsTerminal, e.StdoutIsTerminal = true, true
		prompts := 0
		e.ReadPassword = func() (string, error) { prompts++; return f.password, nil }
		e.TUI = func(ctx context.Context, p cli.TUIParams) error {
			called = true
			before := prompts
			// oturumu sunucuda düşür: jeton dosyası yok → parola istemi gerekirdi, ama kapalı olmalı
			p.Client.SetSession("gecersiz", "x")
			_, reauthErr = p.Client.Me(ctx)
			if prompts != before {
				t.Error("password prompt fired while the TUI owns the terminal")
			}
			return nil
		}
	}, "tui")
	if code != 0 || !called {
		t.Fatalf("code=%d called=%v", code, called)
	}
	var le *cli.LoginError
	if !errorsAs(reauthErr, &le) {
		t.Fatalf("expired session without credentials must surface a LoginError, got %v", reauthErr)
	}
	// ulaşılamayan sunucu
	f.ts.Close()
	called = false
	code, _, _ = f.runWith(func(e *cli.Env) {
		e.StdinIsTerminal, e.StdoutIsTerminal = true, true
		e.TUI = func(ctx context.Context, p cli.TUIParams) error { called = true; return nil }
	}, "tui")
	if code != cli.ExitUnreachable || called {
		t.Fatalf("unreachable: code=%d called=%v", code, called)
	}
}

func errorsAs(err error, target any) bool { return errors.As(err, target) }

// Overview artık `persons_month` taşır (bu ayın anahtar sıralaması); anahtar değişiklikleri
// "people" olayı yayımlar (config olayı üretmeyen SQLite değişiklikleri için).
func TestOverviewPersonsMonthAndPeopleEvent(t *testing.T) {
	f := newCLIFix(t, true)
	f.seedRequests(2)
	c := cli.NewClient(f.ts.URL, nil)
	res, err := c.LoginPassword(context.Background(), f.password)
	if err != nil {
		t.Fatal(err)
	}
	c.SetSession(res.Cookie, res.CSRF)
	o, err := c.Overview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var total int64
	for _, r := range o.PersonsMonth {
		total += r.Requests
	}
	if total != 2 {
		t.Fatalf("persons_month must count this month's requests: %+v", o.PersonsMonth)
	}
	// `llm-router usage` bu alanı kullanır (ayrı /stats çağrısı yok)
	f.ok("usage")
	if n := f.hitCount("GET /admin/api/stats"); n != 0 {
		t.Fatalf("usage must not call /stats any more (%d calls)", n)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch, err := c.Events(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if ev := <-ch; ev.Type != "hello" {
		t.Fatalf("first event %q", ev.Type)
	}
	wait := func(want string) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for {
			select {
			case ev := <-ch:
				if ev.Type == want {
					return
				}
			case <-deadline:
				t.Fatalf("no %q event", want)
			}
		}
	}
	p, err := c.CreatePerson(ctx, "olay-anahtari")
	if err != nil {
		t.Fatal(err)
	}
	wait("people")
	if _, err := c.SetPersonEnabled(ctx, p.Person.ID, false); err != nil {
		t.Fatal(err)
	}
	wait("people")
	if _, err := c.DeletePerson(ctx, p.Person.ID); err != nil {
		t.Fatal(err)
	}
	wait("people")
	// başarısız değişiklik olay üretmez: master duraklatılamaz (409)
	if _, err := c.SetPersonEnabled(ctx, "master", false); err == nil {
		t.Fatal("master pause must be refused")
	}
	select {
	case ev := <-ch:
		if ev.Type == "people" {
			t.Fatal("a refused change must not publish a people event")
		}
	case <-time.After(300 * time.Millisecond):
	}
}

// Gerçek sunucu + gerçek istemciyle: TUI'de gizle → Gizlenenler görünümü → geri getir,
// elle ekle ve abonelik işareti sunucudaki config'e yazılır.
func TestTUIHideAddSubscriptionRoundTrip(t *testing.T) {
	f := newCLIFix(t, true)
	d, _ := newTUIDriver(t, f, 120, 35)
	cfg := f.h.app.Config
	wait := func(what string, cond func() bool) {
		t.Helper()
		for i := 0; i < 100; i++ {
			if cond() {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("%s: durum oluşmadı\n%s", what, d.Text())
	}

	d.Press("3")
	waitText(t, d, "providers", "Fake OpenAI")
	d.Press("down", "down") // Claude Code köprüsü ve Fake Anthropic'in altı: Fake OpenAI
	waitText(t, d, "fake-openai seçili", "Fake OpenAI", "fake-openai")

	// abonelik işareti: sol bölmede p
	d.Press("p")
	wait("abonelik işareti", func() bool { p, _ := cfg().Provider("fake-openai"); return p.Subscription })

	// elle ekle: sol bölmede a → kimlik, ad
	d.Press("a")
	d.Type("elle-model")
	d.Press("enter")
	d.Type("Elle Model")
	d.Press("enter")
	wait("elle ekleme", func() bool {
		for _, m := range cfg().Models {
			if m.ProviderID == "fake-openai" && m.UpstreamID == "elle-model" {
				return m.DisplayName == "Elle Model" && m.Enabled
			}
		}
		return false
	})

	// gizle: modeller bölmesinde − (listenin ilk modeli); model kapanır, katalogda kalır
	d.Press("enter")
	d.Press("-")
	wait("gizleme", func() bool {
		n := 0
		for _, m := range cfg().Models {
			if m.Hidden {
				n++
				if m.Enabled {
					return false
				}
			}
		}
		return n == 1
	})
	waitText(t, d, "gizli sayaç", "1 hidden")

	// Gizlenenler görünümü → geri getir
	d.Press("H")
	waitText(t, d, "hidden view", "Hidden")
	d.Press("u")
	wait("geri getirme", func() bool {
		for _, m := range cfg().Models {
			if m.Hidden {
				return false
			}
		}
		return true
	})
}
