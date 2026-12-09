package admin

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
	"github.com/tekinaltun/llm-router/internal/secure"
	"github.com/tekinaltun/llm-router/internal/state"
	"github.com/tekinaltun/llm-router/internal/store"
)

func testApp(t *testing.T) (*state.App, *Server) {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Default()
	cfg.APIHost, cfg.AdminHost = "127.0.0.1", "127.0.0.1"
	cfg.Providers = []config.Provider{{
		ID: "custom-test", Name: "Test", Kind: "custom", BaseURL: "http://127.0.0.1:1/v1",
		OpenAIBaseURL: "http://127.0.0.1:1/v1", AuthStyle: "bearer", Enabled: true, AllowPrivate: true,
		SourceURL: "https://example.invalid", VerifiedAt: config.VerifiedAt,
	}}
	cfg.Models = []core.Model{{
		ID: "custom-test/model", ProviderID: "custom-test", UpstreamID: "model",
		DisplayName: "model", ContextWindow: 8192, MaxOutput: 1024,
		Capabilities: []string{core.CapText}, Quality: core.TierEconomy, Speed: "fast", Enabled: true,
		SourceURL: "https://example.invalid", VerifiedAt: config.VerifiedAt,
	}}
	cfgPath := dir + "/config.json"
	cfg.Routing.Rules = nil
	cfg.Routing.Routes = nil
	if err := cfg.Save(cfgPath); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(dir + "/router.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	vault, _, err := secure.LoadVault(dir)
	if err != nil {
		t.Fatal(err)
	}
	app := state.New(cfg, cfgPath, dir, st, vault, "test")
	return app, New(app, nil)
}

// Bir sağlayıcı anahtarı ihracatta dosyaya girmeli: aksi hâlde yedek başka
// makinede işe yaramaz. Anahtar keyring'de tutuluyorsa da taşınmalıdır.
func TestExportIncludesProviderKeys(t *testing.T) {
	app, srv := testApp(t)
	const key = "sk-test-1234567890"
	if _, err := app.Registry.SetSecret("custom-test", key); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	srv.exportConfig(rec, httptest.NewRequest("GET", "/admin/api/backup/export", nil), sessionCtx{})
	if rec.Code != 200 {
		t.Fatalf("export status = %d: %s", rec.Code, rec.Body.String())
	}

	var out backupFile
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if got := out.ProviderKeys["custom-test"]; got != key {
		t.Fatalf("exported key = %q, want %q", got, key)
	}
	if out.Version < 2 {
		t.Fatalf("backup version = %d, want >= 2", out.Version)
	}
}

// İçe aktarma, düz anahtarı hedef makinenin kendi kasasına yazmalı; böylece
// yedek farklı bir makinede kullanılabilir.
func TestImportRestoresProviderKeysOnAnotherMachine(t *testing.T) {
	src, srv := testApp(t)
	const key = "sk-another-machine-key"
	if _, err := src.Registry.SetSecret("custom-test", key); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	srv.exportConfig(rec, httptest.NewRequest("GET", "/admin/api/backup/export", nil), sessionCtx{})
	var exported backupFile
	if err := json.Unmarshal(rec.Body.Bytes(), &exported); err != nil {
		t.Fatal(err)
	}

	// Tamamen ayrı bir kurulum: farklı veri dizini, farklı master.key.
	dst, dstSrv := testApp(t)

	body, _ := json.Marshal(map[string]any{"mode": "replace", "payload": exported})
	rec2 := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/admin/api/backup/import", strings.NewReader(string(body)))
	dstSrv.importConfig(rec2, req, sessionCtx{})
	if rec2.Code != 200 {
		t.Fatalf("import status = %d: %s", rec2.Code, rec2.Body.String())
	}

	p, _ := dst.Config().Provider("custom-test")
	got, source, err := dst.Registry.Secret(p)
	if err != nil {
		t.Fatal(err)
	}
	if got != key {
		t.Fatalf("restored key = %q (source %q), want %q", got, source, key)
	}
}

// Uygulama API anahtarları (llmr_...) yedekle taşınmalı: dosyada düz anahtar
// değil, özet bulunur; aynı anahtar hedef makinede çalışmaya devam eder.
func TestImportRestoresAppKeys(t *testing.T) {
	src, srv := testApp(t)
	plain, prefix, err := secure.APIKey()
	if err != nil {
		t.Fatal(err)
	}
	if err := src.Store.CreatePerson(store.Person{ID: "p_app", Name: "App", Kind: "app",
		KeyPrefix: prefix, RateLimitPerMin: 60}, secure.HashToken(plain)); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	srv.exportConfig(rec, httptest.NewRequest("GET", "/admin/api/backup/export", nil), sessionCtx{})
	var exported backupFile
	if err := json.Unmarshal(rec.Body.Bytes(), &exported); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, bp := range exported.People {
		if bp.ID == "p_app" && bp.KeyHash != "" {
			found = true
		}
	}
	if !found {
		t.Fatalf("backup is missing the app key hash: %+v", exported.People)
	}
	if strings.Contains(rec.Body.String(), plain) {
		t.Fatal("backup contains the plain API key; only the hash may travel")
	}

	dst, dstSrv := testApp(t)
	body, _ := json.Marshal(map[string]any{"mode": "replace", "payload": exported})
	rec2 := httptest.NewRecorder()
	dstSrv.importConfig(rec2, httptest.NewRequest("POST", "/admin/api/backup/import", strings.NewReader(string(body))), sessionCtx{})
	if rec2.Code != 200 {
		t.Fatalf("import status = %d: %s", rec2.Code, rec2.Body.String())
	}
	if _, ok, err := dst.Store.PersonByKeyHash(secure.HashToken(plain)); err != nil || !ok {
		t.Fatalf("restored app key not usable (ok=%v err=%v)", ok, err)
	}
}

// Silinmiş (deleted) kişi yedeğe girmez; yedekteki bir kişi silinmiş bir satırla
// çakışırsa kalıcı silinip yedekteki kayıt (silinmemiş olarak) geri yüklenir.
func TestBackupSkipsDeletedAndImportRevivesOverDeleted(t *testing.T) {
	src, srv := testApp(t)
	for _, id := range []string{"p_keep", "p_gone"} {
		if err := src.Store.CreatePerson(store.Person{ID: id, Name: id, Kind: "app", RateLimitPerMin: 60}, "hash-"+id); err != nil {
			t.Fatal(err)
		}
	}
	if err := src.Store.MarkPersonDeleted("p_gone"); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	srv.exportConfig(rec, httptest.NewRequest("GET", "/admin/api/backup/export", nil), sessionCtx{})
	var exported backupFile
	if err := json.Unmarshal(rec.Body.Bytes(), &exported); err != nil {
		t.Fatal(err)
	}
	for _, bp := range exported.People {
		if bp.ID == "p_gone" {
			t.Fatal("deleted person exported")
		}
	}

	// Hedefte p_keep silinmiş durumda; yedekten geri yüklenmeli.
	dst, dstSrv := testApp(t)
	if err := dst.Store.CreatePerson(store.Person{ID: "p_keep", Name: "old"}, "hash-p_keep"); err != nil {
		t.Fatal(err)
	}
	if err := dst.Store.MarkPersonDeleted("p_keep"); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"mode": "merge", "payload": exported})
	rec2 := httptest.NewRecorder()
	dstSrv.importConfig(rec2, httptest.NewRequest("POST", "/admin/api/backup/import", strings.NewReader(string(body))), sessionCtx{})
	if rec2.Code != 200 {
		t.Fatalf("import status = %d: %s", rec2.Code, rec2.Body.String())
	}
	p, ok, _ := dst.Store.PersonByID("p_keep")
	if !ok || p.Deleted || p.Disabled || p.Name != "p_keep" {
		t.Fatalf("person not restored over the deleted row: %+v ok=%v", p, ok)
	}
}
