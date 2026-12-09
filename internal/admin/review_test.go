package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
	"github.com/tekinaltun/llm-router/internal/state"
	"github.com/tekinaltun/llm-router/internal/store"
)

type handlerFn func(http.ResponseWriter, *http.Request, sessionCtx)

func call(t *testing.T, h handlerFn, method string, body any, pv map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var rd *bytes.Reader
	switch b := body.(type) {
	case nil:
		rd = bytes.NewReader(nil)
	case []byte:
		rd = bytes.NewReader(b)
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		rd = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, "/x", rd)
	for k, v := range pv {
		req.SetPathValue(k, v)
	}
	rec := httptest.NewRecorder()
	h(rec, req, sessionCtx{})
	return rec
}

func mkModel(id, prov string) core.Model {
	return core.Model{ID: id, ProviderID: prov, UpstreamID: id, DisplayName: id, ContextWindow: 8192, MaxOutput: 1024,
		Capabilities: []string{core.CapText}, Quality: core.TierEconomy, Speed: "fast", Enabled: true,
		SourceURL: "https://example.invalid", VerifiedAt: config.VerifiedAt}
}

// mid, sağlayıcının upstream kimliğiyle bulunan modelin (Normalize ile türetilmiş) kimliği.
func mid(app *state.App, upstream string) string {
	for _, m := range app.Config().Models {
		if m.UpstreamID == upstream {
			return m.ID
		}
	}
	return ""
}

func exportBackup(t *testing.T, srv *Server) backupFile {
	t.Helper()
	rec := httptest.NewRecorder()
	srv.exportConfig(rec, httptest.NewRequest("GET", "/x", nil), sessionCtx{})
	var out backupFile
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func importBody(mode string, b backupFile) map[string]any {
	return map[string]any{"mode": mode, "payload": b}
}

func TestImportRequiresValidMode(t *testing.T) {
	_, srv := testApp(t)
	b := exportBackup(t, srv)
	for _, mode := range []string{"", "mrge", "REPLACE", "append"} {
		rec := call(t, srv.importConfig, "POST", importBody(mode, b), nil)
		if rec.Code != 400 {
			t.Fatalf("mode %q: status %d, want 400 (%s)", mode, rec.Code, rec.Body.String())
		}
	}
	if rec := call(t, srv.importConfig, "POST", importBody("merge", b), nil); rec.Code != 200 {
		t.Fatalf("merge: %d %s", rec.Code, rec.Body.String())
	}
}

// Yedek mevcut kişiye dokunmaz: iptal edilmiş kişi açılmaz, anahtarı değişmez.
func TestImportDoesNotTouchExistingPerson(t *testing.T) {
	app, srv := testApp(t)
	if err := app.Store.CreatePerson(store.Person{ID: "p1", Name: "Orig", Kind: "person", RateLimitPerMin: 5}, "hash-orig"); err != nil {
		t.Fatal(err)
	}
	if err := app.Store.DisablePerson("p1", true); err != nil {
		t.Fatal(err)
	}
	b := exportBackup(t, srv)
	b.People = []backupPerson{{ID: "p1", Name: "Other", Kind: "person", KeyHash: "hash-backup", KeyPrefix: "x", RateLimitPerMin: 99}}
	for _, mode := range []string{"merge", "replace"} {
		rec := call(t, srv.importConfig, "POST", importBody(mode, b), nil)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", mode, rec.Code, rec.Body.String())
		}
		p, _, _ := app.Store.PersonByID("p1")
		if !p.Disabled || p.KeyHash != "hash-orig" || p.Name != "Orig" || p.RateLimitPerMin != 5 {
			t.Fatalf("%s import changed the existing person: %+v", mode, p)
		}
	}
}

func TestMergeConfigEmptyBackupKeepsRulesAndLists(t *testing.T) {
	dst := config.Default()
	dst.Routing.AllowModels = []string{"a/b"}
	dst.Routing.DenyModels = []string{"c/d"}
	rules := len(dst.Routing.Rules)
	src := config.Default()
	src.Routing.Rules, src.Routing.AllowModels, src.Routing.DenyModels = nil, nil, nil
	mergeConfig(dst, src)
	if len(dst.Routing.Rules) != rules || len(dst.Routing.AllowModels) != 1 || len(dst.Routing.DenyModels) != 1 {
		t.Fatalf("empty backup wiped data: rules=%d allow=%v deny=%v", len(dst.Routing.Rules), dst.Routing.AllowModels, dst.Routing.DenyModels)
	}
	// Dolu yedek: kural değiştirir, liste ekler.
	src.Routing.AllowModels = []string{"a/b", "e/f"}
	src.Routing.Rules = []config.RouteRule{{Task: dst.Routing.Rules[0].Task, Tier: dst.Routing.Rules[0].Tier, Primary: "x/y"}}
	mergeConfig(dst, src)
	if dst.Routing.Rules[0].Primary != "x/y" || len(dst.Routing.Rules) != rules || strings.Join(dst.Routing.AllowModels, ",") != "a/b,e/f" {
		t.Fatalf("merge result wrong: %+v allow=%v", dst.Routing.Rules[0], dst.Routing.AllowModels)
	}
}

func TestImportRejectsUnsafeConfig(t *testing.T) {
	app, srv := testApp(t)
	if _, err := app.Registry.SetSecret("custom-test", "sk-secret"); err != nil {
		t.Fatal(err)
	}
	// 1) Köprü yalnız 127.0.0.1.
	b := exportBackup(t, srv)
	b.Config.Connect.ListenHost = "0.0.0.0"
	if rec := call(t, srv.importConfig, "POST", importBody("replace", b), nil); rec.Code != 400 || !strings.Contains(rec.Body.String(), "127.0.0.1") {
		t.Fatalf("connect host: %d %s", rec.Code, rec.Body.String())
	}
	// 2) Anahtarı kayıtlı özel sağlayıcının adresi değişiyor: önce sına-onayla.
	b = exportBackup(t, srv)
	pi := provIdx(b.Config, "custom-test")
	b.Config.Providers[pi].BaseURL = "http://127.0.0.1:2/v1"
	b.Config.Providers[pi].OpenAIBaseURL = "http://127.0.0.1:2/v1"
	if rec := call(t, srv.importConfig, "POST", importBody("replace", b), nil); rec.Code != 400 || !strings.Contains(rec.Body.String(), "approved") {
		t.Fatalf("unapproved address change: %d %s", rec.Code, rec.Body.String())
	}
	if p, _ := app.Config().Provider("custom-test"); strings.Contains(p.BaseURL, ":2/") {
		t.Fatal("rejected import was applied")
	}
	// 3) Onaylansa bile metadata adresi reddedilir.
	b.Config.Providers[pi].BaseURL = "http://169.254.169.254/v1"
	b.Config.Providers[pi].OpenAIBaseURL = "http://169.254.169.254/v1"
	srv.markApproved("custom-test", "http://169.254.169.254/v1")
	if rec := call(t, srv.importConfig, "POST", importBody("replace", b), nil); rec.Code != 400 || !strings.Contains(rec.Body.String(), "address rejected") {
		t.Fatalf("metadata address: %d %s", rec.Code, rec.Body.String())
	}
	// 4) Onaylı ve güvenli adres kabul edilir.
	b.Config.Providers[pi].BaseURL = "http://127.0.0.1:2/v1"
	b.Config.Providers[pi].OpenAIBaseURL = "http://127.0.0.1:2/v1"
	srv.markApproved("custom-test", "http://127.0.0.1:2/v1")
	if rec := call(t, srv.importConfig, "POST", importBody("replace", b), nil); rec.Code != 200 {
		t.Fatalf("approved import: %d %s", rec.Code, rec.Body.String())
	}
}

// Yedekteki paylaşım ayarı bu makinede geçersizse (ağ arayüzü yok) paylaşım açılmaz.
func TestImportDowngradesInvalidSharing(t *testing.T) {
	app, srv := testApp(t)
	b := exportBackup(t, srv)
	b.Config.Sharing.Mode = "network"
	b.Config.Sharing.Interface = "no-such-iface0"
	rec := call(t, srv.importConfig, "POST", importBody("replace", b), nil)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if app.Config().Sharing.Mode != "off" || !strings.Contains(rec.Body.String(), "warnings") {
		t.Fatalf("sharing mode = %q body=%s", app.Config().Sharing.Mode, rec.Body.String())
	}
}

func provList(app *state.App) []config.Provider {
	return append([]config.Provider(nil), app.Config().Providers...)
}

func TestPutProvidersAddressApproval(t *testing.T) {
	app, srv := testApp(t)
	if err := app.Update(func(c *config.Config) error {
		c.Providers = append(c.Providers, config.Provider{ID: "oai", Name: "OAI", Kind: "openai", BaseURL: "https://api.openai.com/v1",
			AuthStyle: "bearer", SourceURL: "https://x.invalid", VerifiedAt: config.VerifiedAt})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	put := func(ps []config.Provider) *httptest.ResponseRecorder {
		return call(t, srv.putProviders, "PUT", map[string]any{"providers": ps}, nil)
	}
	// Özel sağlayıcı kapalıyken adres değişimi de onay ister.
	ps := provList(app)
	for i := range ps {
		if ps[i].ID == "custom-test" {
			ps[i].Enabled = false
		}
	}
	if rec := put(ps); rec.Code != 200 {
		t.Fatalf("disable: %d %s", rec.Code, rec.Body.String())
	}
	ps = provList(app)
	for i := range ps {
		if ps[i].ID == "custom-test" {
			ps[i].BaseURL = "http://127.0.0.1:3/v1"
		}
	}
	if rec := put(ps); rec.Code != 400 || !strings.Contains(rec.Body.String(), "approved") {
		t.Fatalf("disabled address edit without approval: %d %s", rec.Code, rec.Body.String())
	}
	// Kapalı → açık geçişi de onay ister.
	ps = provList(app)
	for i := range ps {
		if ps[i].ID == "custom-test" {
			ps[i].Enabled = true
		}
	}
	if rec := put(ps); rec.Code != 400 || !strings.Contains(rec.Body.String(), "approved") {
		t.Fatalf("enable without approval: %d %s", rec.Code, rec.Body.String())
	}
	srv.markApproved("custom-test", "http://127.0.0.1:1/v1")
	if rec := put(ps); rec.Code != 200 {
		t.Fatalf("enable with approval: %d %s", rec.Code, rec.Body.String())
	}
	// Özel olmayan sağlayıcının adresi değişirse ValidateUpstreamURL zorunlu.
	ps = provList(app)
	for i := range ps {
		if ps[i].ID == "oai" {
			ps[i].BaseURL = "http://169.254.169.254/v1"
		}
	}
	if rec := put(ps); rec.Code != 400 || !strings.Contains(rec.Body.String(), "address rejected") {
		t.Fatalf("builtin address change: %d %s", rec.Code, rec.Body.String())
	}
	// Yeni sağlayıcı kimliği biçimi.
	ps = provList(app)
	ps = append(ps, config.Provider{ID: "Bad ID", Name: "x", Kind: "openai", BaseURL: "https://api.example.com/v1", AuthStyle: "bearer"})
	if rec := put(ps); rec.Code != 400 {
		t.Fatalf("bad provider id accepted: %d %s", rec.Code, rec.Body.String())
	}
}

func TestPutProvidersDropsOrphanSecret(t *testing.T) {
	app, srv := testApp(t)
	if err := app.Update(func(c *config.Config) error {
		c.Providers = append(c.Providers, config.Provider{ID: "gone", Name: "Gone", Kind: "openai", BaseURL: "https://api.openai.com/v1",
			AuthStyle: "bearer", SourceURL: "https://x.invalid", VerifiedAt: config.VerifiedAt})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Registry.SetSecret("gone", "sk-orphan"); err != nil {
		t.Fatal(err)
	}
	var keep []config.Provider
	for _, p := range provList(app) {
		if p.ID != "gone" {
			keep = append(keep, p)
		}
	}
	if rec := call(t, srv.putProviders, "PUT", map[string]any{"providers": keep}, nil); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if _, _, ok, _ := app.Store.ProviderSecret("gone"); ok {
		t.Fatal("secret of a removed provider is still stored")
	}
}

func TestTestProviderEditedAddressOnlyForCustomOrLMStudio(t *testing.T) {
	app, srv := testApp(t)
	if err := app.Update(func(c *config.Config) error {
		c.Providers = append(c.Providers, config.Provider{ID: "oai", Name: "OAI", Kind: "openai", BaseURL: "https://api.openai.com/v1",
			AuthStyle: "bearer", SourceURL: "https://x.invalid", VerifiedAt: config.VerifiedAt})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	rec := call(t, srv.testProvider, "POST", map[string]any{"base_url": "http://127.0.0.1:9/v1", "allow_private": true}, map[string]string{"id": "oai"})
	if rec.Code != 400 {
		t.Fatalf("edited address on a built-in provider: %d %s", rec.Code, rec.Body.String())
	}
}

func TestPutSettingsKeepsUnsentFields(t *testing.T) {
	app, srv := testApp(t)
	scanModel := mid(app, "model")
	if err := app.Update(func(c *config.Config) error {
		c.Features.ModelCheckMinutes = 30
		c.Features.ResponseCache = true
		c.Connect.RequireSigned = true
		c.Connect.ListenPort = 8791
		c.Logging.RetentionDays = 45
		c.Freebies.ScanModel = scanModel
		c.Consent = config.Consent{Accepted: true, AcceptedAt: "2026-01-01T00:00:00Z"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	rec := call(t, srv.putSettings, "PUT", []byte(`{"features":{"cache_markers":true},"connect":{"enabled":true},"logging":{"content_opt_in":false},"freebies":{"max_scan_usd":0.5}}`), nil)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	c := app.Config()
	if c.Features.ModelCheckMinutes != 30 || !c.Features.ResponseCache || !c.Features.CacheMarkers {
		t.Fatalf("features: %+v", c.Features)
	}
	if !c.Connect.RequireSigned || c.Connect.ListenPort != 8791 || !c.Connect.Enabled {
		t.Fatalf("connect: %+v", c.Connect)
	}
	if c.Logging.RetentionDays != 45 || c.Freebies.ScanModel != scanModel || c.Freebies.MaxScanUSD != 0.5 {
		t.Fatalf("logging/freebies: %+v %+v", c.Logging, c.Freebies)
	}
	if rec := call(t, srv.putSettings, "PUT", []byte(`{"connect":{"listen_host":"0.0.0.0"}}`), nil); rec.Code != 400 {
		t.Fatalf("non-loopback bridge accepted: %d", rec.Code)
	}
	call(t, srv.putSettings, "PUT", []byte(`{"consent":false}`), nil)
	if c := app.Config(); c.Consent.Accepted || c.Consent.AcceptedAt != "" {
		t.Fatalf("consent not cleared: %+v", c.Consent)
	}
}

func TestPutPersonKeepsUnsentFields(t *testing.T) {
	app, srv := testApp(t)
	exp := time.Now().AddDate(0, 0, 10)
	if err := app.Store.CreatePerson(store.Person{ID: "p1", Name: "A", Kind: "person", AllowedModels: []string{"x/y"},
		DailyRequests: 7, RateLimitPerMin: 11, ExpiresAt: exp}, "h"); err != nil {
		t.Fatal(err)
	}
	if rec := call(t, srv.putPerson, "PUT", []byte(`{"name":"B"}`), map[string]string{"id": "p1"}); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	p, _, _ := app.Store.PersonByID("p1")
	if p.Name != "B" || len(p.AllowedModels) != 1 || p.DailyRequests != 7 || p.RateLimitPerMin != 11 || p.ExpiresAt.IsZero() {
		t.Fatalf("unsent fields were lost: %+v", p)
	}
	// Açıkça gönderilenler uygulanır: boş liste temizler, 0 gün süreyi kaldırır.
	call(t, srv.putPerson, "PUT", []byte(`{"allowed_models":[],"expires_in_days":0,"daily_requests":0}`), map[string]string{"id": "p1"})
	p, _, _ = app.Store.PersonByID("p1")
	if len(p.AllowedModels) != 0 || !p.ExpiresAt.IsZero() || p.DailyRequests != 0 {
		t.Fatalf("explicit fields not applied: %+v", p)
	}
	if rec := call(t, srv.putPerson, "PUT", []byte(`{}`), map[string]string{"id": "nope"}); rec.Code != 404 {
		t.Fatalf("unknown person: %d", rec.Code)
	}
}

func TestPutLimitsPartialAndValidated(t *testing.T) {
	app, srv := testApp(t)
	if err := app.Store.CreatePerson(store.Person{ID: "p1", Name: "A", DailyRequests: 7, MonthlyTokens: 9}, "h"); err != nil {
		t.Fatal(err)
	}
	if err := app.Update(func(c *config.Config) error {
		p := &c.Providers[provIdx(c, "custom-test")]
		p.RateLimitRPM, p.RateLimitRPD = 12, 34
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	rec := call(t, srv.putLimits, "PUT", []byte(`{"providers":[{"id":"custom-test","rate_limit_rpm":20}],"people":[{"id":"p1","daily_requests":8}]}`), nil)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if p, _ := app.Config().Provider("custom-test"); p.RateLimitRPM != 20 || p.RateLimitRPD != 34 {
		t.Fatalf("provider limits: %+v", p)
	}
	if p, _, _ := app.Store.PersonByID("p1"); p.DailyRequests != 8 || p.MonthlyTokens != 9 {
		t.Fatalf("person limits: %+v", p)
	}
	for _, body := range []string{
		`{"people":[{"id":"nobody","daily_requests":1}]}`,
		`{"providers":[{"id":"nope","rate_limit_rpm":1}]}`,
	} {
		if rec := call(t, srv.putLimits, "PUT", []byte(body), nil); rec.Code != 404 {
			t.Fatalf("unknown id %s: %d", body, rec.Code)
		}
	}
	if rec := call(t, srv.putLimits, "PUT", []byte(`{"people":[{"id":"p1","daily_requests":-1}]}`), nil); rec.Code != 400 {
		t.Fatalf("negative: %d", rec.Code)
	}
}

func TestPairingApprovalIsSingleShotAndSkipsRevoked(t *testing.T) {
	app, srv := testApp(t)
	exp := time.Now().Add(time.Hour)
	if err := app.Store.CreatePairing("pr1", "s1", "c1", "laptop", "", "", exp); err != nil {
		t.Fatal(err)
	}
	rec := call(t, srv.approvePairing, "POST", nil, map[string]string{"id": "pr1"})
	if rec.Code != 200 {
		t.Fatalf("approve: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		PersonID string `json:"person_id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	before, _, _ := app.Store.PersonByID(out.PersonID)
	if rec := call(t, srv.approvePairing, "POST", nil, map[string]string{"id": "pr1"}); rec.Code == 200 {
		t.Fatalf("second approval succeeded: %s", rec.Body.String())
	}
	after, _, _ := app.Store.PersonByID(out.PersonID)
	if before.KeyHash != after.KeyHash {
		t.Fatal("second approval rotated the key")
	}
	// İptal edilmiş kişiye eşleştirme onayı reddedilir ve kişi açılmaz.
	if err := app.Store.CreatePerson(store.Person{ID: "pv", Name: "V"}, "hv"); err != nil {
		t.Fatal(err)
	}
	_ = app.Store.DisablePerson("pv", true)
	if err := app.Store.CreatePairing("pr2", "s2", "c2", "phone", "", "pv", exp); err != nil {
		t.Fatal(err)
	}
	if rec := call(t, srv.approvePairing, "POST", nil, map[string]string{"id": "pr2"}); rec.Code != 409 {
		t.Fatalf("revoked person approval: %d %s", rec.Code, rec.Body.String())
	}
	if p, _, _ := app.Store.PersonByID("pv"); !p.Disabled || p.KeyHash != "hv" {
		t.Fatalf("revoked person changed: %+v", p)
	}
}

func TestResetKeyDeleteAndInviteEdges(t *testing.T) {
	app, srv := testApp(t)
	if rec := call(t, srv.deletePerson, "DELETE", nil, map[string]string{"id": "nope"}); rec.Code != 404 {
		t.Fatalf("delete unknown: %d", rec.Code)
	}
	_ = app.Store.CreatePerson(store.Person{ID: "p1", Name: "A"}, "h1")
	if rec := call(t, srv.resetPersonKey, "POST", nil, map[string]string{"id": "p1"}); rec.Code != 200 {
		t.Fatalf("reset: %d", rec.Code)
	}
	call(t, srv.deletePerson, "DELETE", nil, map[string]string{"id": "p1"})
	if rec := call(t, srv.resetPersonKey, "POST", nil, map[string]string{"id": "p1"}); rec.Code != 409 {
		t.Fatalf("reset of revoked person: %d", rec.Code)
	}
	if p, _, _ := app.Store.PersonByID("p1"); !p.Disabled {
		t.Fatal("reset re-enabled a revoked person")
	}
	rec := call(t, srv.postInvite, "POST", map[string]any{"ttl_minutes": 99999}, nil)
	var inv struct {
		ExpiresAt time.Time `json:"expires_at"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &inv)
	if d := time.Until(inv.ExpiresAt); d < 23*time.Hour || d > 24*time.Hour+time.Minute {
		t.Fatalf("ttl not clamped to 1440 min: %s", d)
	}
}

func TestDeleteProviderCleansRoutesAndRules(t *testing.T) {
	app, srv := testApp(t)
	base := mid(app, "model")
	if err := app.Update(func(c *config.Config) error {
		c.Providers = append(c.Providers, config.Provider{ID: "pb", Name: "B", Kind: "custom", BaseURL: "http://127.0.0.1:1/v1",
			OpenAIBaseURL: "http://127.0.0.1:1/v1", AuthStyle: "none", AllowPrivate: true, SourceURL: "https://x.invalid", VerifiedAt: config.VerifiedAt})
		c.Models = append(c.Models, mkModel("pb/m", "pb"))
		c.Routing.Routes = []config.CustomRoute{{Name: "r", Models: []string{base, "pb/m"}}}
		c.Routing.Rules = []config.RouteRule{{Task: "chat", Tier: core.TierBalanced, Primary: "pb/m", Fallbacks: []string{base}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Registry.SetSecret("pb", "k"); err != nil {
		t.Fatal(err)
	}
	if rec := call(t, srv.deleteProvider, "DELETE", nil, map[string]string{"id": "pb"}); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	c := app.Config()
	if got := c.Routing.Routes[0].Models; len(got) != 1 || got[0] != base {
		t.Fatalf("route not cleaned: %v", got)
	}
	if r := c.Routing.Rules[0]; r.Primary != base || len(r.Fallbacks) != 0 {
		t.Fatalf("rule not cleaned: %+v", r)
	}
	if _, _, ok, _ := app.Store.ProviderSecret("pb"); ok {
		t.Fatal("secret survived provider deletion")
	}
	// Yalnız bu sağlayıcının modeline dayanan kural varsa silme reddedilir.
	if err := app.Update(func(c *config.Config) error {
		c.Providers = append(c.Providers, config.Provider{ID: "pc", Name: "C", Kind: "custom", BaseURL: "http://127.0.0.1:1/v1",
			OpenAIBaseURL: "http://127.0.0.1:1/v1", AuthStyle: "none", AllowPrivate: true, SourceURL: "https://x.invalid", VerifiedAt: config.VerifiedAt})
		c.Models = append(c.Models, mkModel("pc/m", "pc"))
		c.Routing.Rules = []config.RouteRule{{Task: "chat", Tier: core.TierBalanced, Primary: "pc/m"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if rec := call(t, srv.deleteProvider, "DELETE", nil, map[string]string{"id": "pc"}); rec.Code != 400 {
		t.Fatalf("delete of the only rule model's provider: %d %s", rec.Code, rec.Body.String())
	}
}

func jsonServer(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return s
}

// provIdx, sağlayıcının dizideki yerini bulur (Normalize kimliğe göre sıralar).
func provIdx(c *config.Config, id string) int {
	for i := range c.Providers {
		if c.Providers[i].ID == id {
			return i
		}
	}
	return -1
}

func pointCustomTestAt(t *testing.T, app *state.App, base string) {
	t.Helper()
	if err := app.Update(func(c *config.Config) error {
		p := &c.Providers[provIdx(c, "custom-test")]
		p.BaseURL, p.OpenAIBaseURL = base, base
		p.AuthStyle = "none"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// Aynı kimlik listede iki kez gelirse tek model eklenir.
func TestDiscoverModelsIgnoresDuplicateIDs(t *testing.T) {
	app, srv := testApp(t)
	up := jsonServer(t, func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, 200, map[string]any{"data": []any{map[string]any{"id": "alpha"}, map[string]any{"id": "alpha"}, map[string]any{"id": "beta"}}})
	})
	pointCustomTestAt(t, app, up.URL+"/v1")
	p, _ := app.Config().Provider("custom-test")
	res, err := srv.discoverModels(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if res.Added != 2 {
		t.Fatalf("added = %d, want 2", res.Added)
	}
	n := 0
	for _, m := range app.Config().Models {
		if m.UpstreamID == "alpha" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("alpha present %d times", n)
	}
}

func TestSuggestRouteReplaceEmptyKeepsListAndDedupes(t *testing.T) {
	app, srv := testApp(t)
	var calls atomic.Int32
	base := mid(app, "model")
	up := jsonServer(t, func(w http.ResponseWriter, r *http.Request) {
		spec := `{"summary":"s","include_kinds":["paid"],"sort":"none"}`
		if calls.Add(1) > 1 || strings.Contains(r.Header.Get("X-Test-Mode"), "all") {
			spec = `{"summary":"s","sort":"none"}`
		}
		WriteJSON(w, 200, map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": spec}}}})
	})
	pointCustomTestAt(t, app, up.URL+"/v1")
	if err := app.Update(func(c *config.Config) error {
		c.Models = append(c.Models, mkModel("test/two", "custom-test"))
		c.Routing.Routes = []config.CustomRoute{{Name: "r", Models: []string{base}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// 1) Hiç aday yok (yalnız "paid") + Replace: liste boşaltılmaz.
	rec := call(t, srv.suggestRouteModels, "POST", map[string]any{"route": "r", "prompt": "pahalı olanlar", "replace": true, "selector": base}, nil)
	if rec.Code != 422 {
		t.Fatalf("empty replace: %d %s", rec.Code, rec.Body.String())
	}
	if got := app.Config().Routing.Routes[0].Models; len(got) != 1 {
		t.Fatalf("route was emptied: %v", got)
	}
	// 2) Bilinmeyen yönlendirme: 404.
	if rec := call(t, srv.suggestRouteModels, "POST", map[string]any{"route": "zzz", "prompt": "x", "selector": base}, nil); rec.Code != 404 {
		t.Fatalf("unknown route: %d", rec.Code)
	}
	// 3) Ekleme: yalnız yeni model eklenir, yinelenen yok.
	rec = call(t, srv.suggestRouteModels, "POST", map[string]any{"route": "r", "prompt": "hepsi", "selector": base}, nil)
	if rec.Code != 200 {
		t.Fatalf("append: %d %s", rec.Code, rec.Body.String())
	}
	got := app.Config().Routing.Routes[0].Models
	seen := map[string]int{}
	for _, id := range got {
		seen[id]++
	}
	if got[0] != base || seen[base] != 1 || seen["test/two"] != 1 {
		t.Fatalf("route = %v", got)
	}
	for id, n := range seen {
		if n != 1 {
			t.Fatalf("%s appears %d times in %v", id, n, got)
		}
	}
}

func TestOpenRouterPriceParsing(t *testing.T) {
	body := []byte(`{"data":[
 {"id":"a/ok","pricing":{"prompt":"0.000001","completion":"0.000002","input_cache_read":"0.0000001"}},
 {"id":"a/dynamic","pricing":{"prompt":"-1","completion":"-1"}},
 {"id":"a/empty","pricing":{"prompt":"","completion":"0.000002"}},
 {"id":"a/bad","pricing":{"prompt":"abc","completion":"0.000002"}},
 {"id":"a/free","pricing":{"prompt":"0","completion":"0"}}]}`)
	got, err := parseOpenRouterPrices(body)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a/dynamic", "a/empty", "a/bad"} {
		if _, ok := got[id]; ok {
			t.Fatalf("%s should be skipped", id)
		}
	}
	ok := got["a/ok"]
	if ok.In != 1 || ok.Out != 2 || !ok.HasCacheRead || ok.HasCacheWrite {
		t.Fatalf("a/ok = %+v", ok)
	}
	if f, present := got["a/free"]; !present || f.In != 0 || f.HasCacheRead {
		t.Fatalf("a/free = %+v present=%v", f, present)
	}
}

func TestCacheServes(t *testing.T) {
	now := time.Now()
	if cacheServes(false, now, true, false, time.Minute) {
		t.Fatal("error result must not be served from cache")
	}
	if !cacheServes(false, now, true, true, time.Minute) {
		t.Fatal("fresh ok result should be cached")
	}
	if !cacheServes(true, now, true, false, time.Minute) {
		t.Fatal("forced refresh right after a call must be throttled")
	}
	if cacheServes(true, now.Add(-refreshGap-time.Second), true, true, time.Minute) {
		t.Fatal("forced refresh after the gap must re-fetch")
	}
}

func TestMonitoringEdges(t *testing.T) {
	app, srv := testApp(t)
	if rec := call(t, srv.getRequest, "GET", nil, map[string]string{"id": "none"}); rec.Code != 404 {
		t.Fatalf("unknown request: %d", rec.Code)
	}
	if rec := call(t, srv.getContent, "GET", nil, map[string]string{"id": "none"}); rec.Code != 404 {
		t.Fatalf("unknown content: %d", rec.Code)
	}
	if err := app.Store.SaveContent("r1", "", "", []byte("not json {"), []byte("resp"), time.Hour); err != nil {
		t.Fatal(err)
	}
	rec := call(t, srv.getContent, "GET", nil, map[string]string{"id": "r1"})
	var out map[string]any
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil || out["request_body"] != "not json {" {
		t.Fatalf("invalid-JSON content: %d %s", rec.Code, rec.Body.String())
	}
	req := httptest.NewRequest("GET", "/x?group=bogus", nil)
	rec = httptest.NewRecorder()
	srv.getStats(rec, req, sessionCtx{})
	if rec.Code != 400 {
		t.Fatalf("bad group: %d", rec.Code)
	}
}

func TestLoginBodyLimitAndSecureCookieFlag(t *testing.T) {
	_, srv := testApp(t)
	big := `{"password":"` + strings.Repeat("a", 100<<10) + `"}`
	req := httptest.NewRequest("POST", "/admin/api/login", strings.NewReader(big))
	req.RemoteAddr = "127.0.0.1:5555"
	rec := httptest.NewRecorder()
	srv.login(rec, req)
	if rec.Code != 400 {
		t.Fatalf("oversized login body: %d", rec.Code)
	}
	r := httptest.NewRequest("GET", "/", nil)
	if isSecureRequest(r) {
		t.Fatal("plain http must not be secure")
	}
	r.Header.Set("X-Forwarded-Proto", "https")
	if !isSecureRequest(r) {
		t.Fatal("https forward must be secure")
	}
}

func TestScanFreebiesRejectsConcurrentScan(t *testing.T) {
	_, srv := testApp(t)
	scanMu.Lock()
	defer scanMu.Unlock()
	rec := call(t, srv.scanFreebies, "POST", map[string]any{"confirm_cost": true}, nil)
	if rec.Code != 409 {
		t.Fatalf("concurrent scan: %d %s", rec.Code, rec.Body.String())
	}
}

func TestEffectiveCheckMinutes(t *testing.T) {
	for in, want := range map[int]int{-5: 0, 0: 0, 1: 15, 14: 15, 15: 15, 90: 90} {
		if got := effectiveCheckMinutes(in); got != want {
			t.Fatalf("%d -> %d, want %d", in, got, want)
		}
	}
	app, srv := testApp(t)
	rec := call(t, srv.putModelCheckSchedule, "POST", map[string]any{"minutes": 3}, nil)
	if rec.Code != 200 || app.Config().Features.ModelCheckMinutes != 15 {
		t.Fatalf("schedule 3 -> %d (%d)", app.Config().Features.ModelCheckMinutes, rec.Code)
	}
}

// Zamanlayıcının son kontrol zamanı yeniden başlatmada korunur.
func TestSchedulerLastCheckPersists(t *testing.T) {
	app, srv := testApp(t)
	when := time.Now().Add(-3 * time.Minute).UTC().Truncate(time.Second)
	if err := app.Store.SetMeta(metaLastCheck, when.Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	srv2 := New(app, nil)
	defer srv2.Close()
	srv.Close()
	if !srv2.lastCheck.Equal(when) {
		t.Fatalf("lastCheck = %s, want %s", srv2.lastCheck, when)
	}
}

// Server.Close çalışan model kontrolünü iptal eder.
func TestCloseCancelsRunningCheck(t *testing.T) {
	app, srv := testApp(t)
	started := make(chan struct{}, 1)
	up := jsonServer(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
		case <-time.After(15 * time.Second):
		}
	})
	pointCustomTestAt(t, app, up.URL+"/v1")
	if !srv.startCheck("list", "", "manual") {
		t.Fatal("check did not start")
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("check never reached the provider")
	}
	srv.Close()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		srv.checkMu.Lock()
		running := srv.check != nil && srv.check.Running
		srv.checkMu.Unlock()
		if !running {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("check kept running after Close")
}
