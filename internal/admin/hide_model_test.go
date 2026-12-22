package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
)

// "−" düğmesi modeli gizler ve kullanıma kapatır: yönlendirmelerden çıkar, katalogda kalır,
// keşif geri açmaz; Geri getir açar ve özel yönlendirmelerine döndürür.
func TestHideCatalogModelLifecycle(t *testing.T) {
	app, srv := testApp(t)
	up := jsonServer(t, func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, 200, map[string]any{"data": []any{map[string]any{"id": "alpha"}, map[string]any{"id": "beta"}}})
	})
	pointCustomTestAt(t, app, up.URL+"/v1")
	discover := func() {
		t.Helper()
		p, _ := app.Config().Provider("custom-test")
		if _, err := srv.discoverModels(context.Background(), p); err != nil {
			t.Fatal(err)
		}
	}
	discover()
	find := func(upstream string) (core.Model, int) {
		n := 0
		var got core.Model
		for _, m := range app.Config().Models {
			if m.ProviderID == "custom-test" && m.UpstreamID == upstream {
				got = m
				n++
			}
		}
		return got, n
	}
	a, _ := find("alpha")
	b, _ := find("beta")
	if a.ID == "" || b.ID == "" {
		t.Fatalf("keşif iki modeli eklemeliydi: %q %q", a.ID, b.ID)
	}
	if err := app.Update(func(c *config.Config) error {
		for i := range c.Models {
			if c.Models[i].ID == a.ID { // sağlık kontrolü kapatmış olsun: gizleme bunu da silmeli
				c.Models[i].AutoDisabled = true
			}
		}
		c.Routing.Routes = []config.CustomRoute{
			{Name: "t1", Mode: "fallback", Models: []string{a.ID, b.ID}},
			{Name: "t2", Mode: "fallback", Models: []string{b.ID, a.ID}},
			{Name: "t3", Mode: "fallback", Models: []string{b.ID}},
		}
		c.Routing.Rules = []config.RouteRule{
			{Task: core.TaskDefault, Tier: core.TierEconomy, Primary: a.ID, Effort: "low", Fallbacks: []string{b.ID}},
			{Task: core.TaskDefault, Tier: core.TierBalanced, Primary: b.ID, Effort: "low"},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	post := func(path string, h func(http.ResponseWriter, *http.Request, sessionCtx), id string) (int, string) {
		t.Helper()
		req := httptest.NewRequest("POST", path, strings.NewReader(`{"id":"`+id+`"}`))
		rec := httptest.NewRecorder()
		h(rec, req, sessionCtx{})
		return rec.Code, rec.Body.String()
	}
	hide := func(id string) (int, string) { return post("/admin/api/models/hide", srv.hideCatalogModel, id) }
	unhide := func(id string) (int, string) { return post("/admin/api/models/unhide", srv.unhideCatalogModel, id) }

	// Yedeği olmayan kuralın tek modeli gizlenemez; hiçbir şey değişmez.
	if code, body := hide(b.ID); code != 409 || !strings.Contains(body, "yalnız bu modeli") {
		t.Fatalf("kuralın tek modeli reddedilmeli: %d %s", code, body)
	}
	if got, _ := find("beta"); got.Hidden || !got.Enabled || len(app.Config().Routing.Routes[0].Models) != 2 {
		t.Fatal("reddedilen gizleme hiçbir şeyi değiştirmemeli")
	}
	if code, _ := hide("yok/yok"); code != 404 {
		t.Fatalf("bilinmeyen model 404 olmalı: %d", code)
	}
	if code, _ := unhide(b.ID); code != 409 {
		t.Fatalf("gizli olmayan model geri getirilemez: %d", code)
	}

	// alpha gizlenir: kapanır, yönlendirmelerden ve kural zincirinden çıkar, katalogda kalır.
	if code, body := hide(a.ID); code != 200 || !strings.Contains(body, `"t1"`) || !strings.Contains(body, `"t2"`) || strings.Contains(body, `"t3"`) {
		t.Fatalf("gizleme: %d %s", code, body)
	}
	got, n := find("alpha")
	if n != 1 || !got.Hidden || got.Enabled || got.AutoDisabled {
		t.Fatalf("alpha gizli+kapalı (otomatik kapatma da silinmiş) olmalı: n=%d %+v", n, got)
	}
	c := app.Config()
	if r := c.Routing.Routes; len(r[0].Models) != 1 || r[0].Models[0] != b.ID || len(r[1].Models) != 1 || r[1].Models[0] != b.ID {
		t.Fatalf("t1 ve t2 yalnız beta kalmalı: %v %v", r[0].Models, r[1].Models)
	}
	if r0 := c.Routing.Rules[0]; r0.Primary != b.ID || len(r0.Fallbacks) != 0 {
		t.Fatalf("kuralın birincili beta'ya geçmeli: %+v", r0)
	}

	// Modelleri getir gizliyi ne açar ne çoğaltır.
	discover()
	if got, n := find("alpha"); n != 1 || !got.Hidden || got.Enabled {
		t.Fatalf("keşif gizli modele dokunmamalı: n=%d %+v", n, got)
	}
	// Elle ekle gizli modele geri getirme yolunu gösterir.
	areq := httptest.NewRequest("POST", "/admin/api/providers/custom-test/models", strings.NewReader(`{"upstream_id":"alpha"}`))
	areq.SetPathValue("id", "custom-test")
	arec := httptest.NewRecorder()
	srv.addProviderModel(arec, areq, sessionCtx{})
	if arec.Code != 409 || !strings.Contains(arec.Body.String(), "gizli") {
		t.Fatalf("elle ekleme gizli modeli göstermeli: %d %s", arec.Code, arec.Body.String())
	}
	// Gizli model diske yazılır, yeniden yüklenir.
	re, _, err := config.Load(app.CfgPath, false)
	if err != nil {
		t.Fatal(err)
	}
	reHidden := false
	for _, m := range re.Models {
		if m.ID == a.ID && m.Hidden && !m.Enabled {
			reHidden = true
		}
	}
	if !reHidden {
		t.Fatal("gizli durum kalıcı değil")
	}

	// Model tablosu: kapalı kalan gizli model gizli kalır; tabloda açılan artık gizli sayılmaz.
	save := func(enableAlpha bool) {
		t.Helper()
		models := append([]core.Model(nil), app.Config().Models...)
		for i := range models {
			if models[i].ID == a.ID {
				models[i].Enabled = enableAlpha
			}
		}
		b, _ := json.Marshal(map[string]any{"models": models})
		rec := httptest.NewRecorder()
		srv.putModels(rec, httptest.NewRequest("PUT", "/admin/api/models", strings.NewReader(string(b))), sessionCtx{})
		if rec.Code != 200 {
			t.Fatalf("model tablosu kaydı: %d %s", rec.Code, rec.Body.String())
		}
	}
	save(false)
	if got, _ := find("alpha"); !got.Hidden || got.Enabled {
		t.Fatalf("tabloda kapalı kalan model gizli kalmalı: %+v", got)
	}
	save(true)
	if got, _ := find("alpha"); got.Hidden || !got.Enabled {
		t.Fatalf("tabloda açılan model artık gizli olmamalı: %+v", got)
	}
	// Eski duruma dön: yeniden gizle.
	if code, body := hide(a.ID); code != 200 {
		t.Fatalf("yeniden gizleme: %d %s", code, body)
	}

	// Geri getir: açılır, gizlenirken çıkarıldığı yönlendirmelere döner (sona eklenir); kural zinciri geri gelmez.
	code, body := unhide(a.ID)
	if code != 200 || !strings.Contains(body, `"t1"`) || !strings.Contains(body, `"t2"`) {
		t.Fatalf("geri getirme: %d %s", code, body)
	}
	if got, _ := find("alpha"); got.Hidden || !got.Enabled {
		t.Fatalf("alpha açık ve gizli değil olmalı: %+v", got)
	}
	c = app.Config()
	if r := c.Routing.Routes; len(r[0].Models) != 2 || r[0].Models[1] != a.ID || len(r[1].Models) != 2 || r[1].Models[1] != a.ID || len(r[2].Models) != 1 {
		t.Fatalf("alpha t1 ve t2'ye sona eklenmeli, t3 değişmemeli: %v %v %v", r[0].Models, r[1].Models, r[2].Models)
	}
	if r0 := c.Routing.Rules[0]; r0.Primary != b.ID {
		t.Fatalf("eski kural zinciri geri yüklenmemeli: %+v", r0)
	}
	if code, _ := unhide(a.ID); code != 409 {
		t.Fatalf("ikinci geri getirme reddedilmeli: %d", code)
	}
	// Geri getirilince saklanan yönlendirme kaydı silinir: yeniden gizle-geri getir kendi yönlendirmelerini bulur.
	for _, e := range srv.loadPruned() {
		if e.Model == a.ID {
			t.Fatalf("geri getirilen modelin kaydı silinmeliydi: %+v", e)
		}
	}
}

// Gizleme yönlendirme çıkarma ve kapatmadır: Hidden alanı yoksa JSON'a yazılmaz (eski sürümler yükleyebilsin).
func TestHiddenFieldOmittedWhenFalse(t *testing.T) {
	b, err := json.Marshal(core.Model{ID: "x/y"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "hidden") {
		t.Fatalf("hidden=false JSON'da görünmemeli: %s", b)
	}
	b, _ = json.Marshal(core.Model{ID: "x/y", Hidden: true})
	if !strings.Contains(string(b), `"hidden":true`) {
		t.Fatalf("hidden=true yazılmalı: %s", b)
	}
}

// Claude Code köprüsünün modelleri de gizlenebilir (silinemezler); köprü modelleri her
// yüklemede eklenir ama var olanın durumuna dokunulmaz.
func TestHideClaudeCodeBridgeModelSurvivesReload(t *testing.T) {
	app, srv := testApp(t)
	if err := app.Update(func(c *config.Config) error {
		c.Routing.Rules, c.Routing.Routes = nil, nil
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/admin/api/models/hide", strings.NewReader(`{"id":"claudecode/opus"}`))
	rec := httptest.NewRecorder()
	srv.hideCatalogModel(rec, req, sessionCtx{})
	if rec.Code != 200 {
		t.Fatalf("köprü modeli gizlenebilmeli: %d %s", rec.Code, rec.Body.String())
	}
	re, _, err := config.Load(app.CfgPath, false)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, m := range re.Models {
		if m.ID == "claudecode/opus" {
			n++
			if !m.Hidden || m.Enabled {
				t.Fatalf("yeniden yüklemede gizli+kapalı kalmalı: %+v", m)
			}
		}
	}
	if n != 1 {
		t.Fatalf("köprü modeli yeniden yüklemede bir kez bulunmalı: %d", n)
	}
	req = httptest.NewRequest("POST", "/admin/api/models/unhide", strings.NewReader(`{"id":"claudecode/opus"}`))
	rec = httptest.NewRecorder()
	srv.unhideCatalogModel(rec, req, sessionCtx{})
	if rec.Code != 200 {
		t.Fatalf("köprü modeli geri getirilebilmeli: %d %s", rec.Code, rec.Body.String())
	}
}

// Eski bir taslak (başka istemcide açık kalmış) gizlenen modeli yönlendirmeye geri koyamaz.
func TestPutRoutingRejectsHiddenModel(t *testing.T) {
	app, srv := testApp(t)
	var hiddenID string
	if err := app.Update(func(c *config.Config) error {
		for i := range c.Models {
			if c.Models[i].ProviderID == "custom-test" || c.Models[i].ProviderID == "alibaba-cloud" {
				c.Models[i].Hidden, c.Models[i].Enabled = true, false
				hiddenID = c.Models[i].ID
				return nil
			}
		}
		return nil
	}); err != nil || hiddenID == "" {
		t.Fatalf("gizlenecek model bulunamadı: %v %q", err, hiddenID)
	}
	put := func(rt config.Routing) (int, string) {
		b, _ := json.Marshal(rt)
		rec := httptest.NewRecorder()
		srv.putRouting(rec, httptest.NewRequest("PUT", "/admin/api/routing", strings.NewReader(string(b))), sessionCtx{})
		return rec.Code, rec.Body.String()
	}
	var other string // gizli olmayan, kural için geçerli bir model
	for _, m := range app.Config().Models {
		if !m.Hidden && m.ID != hiddenID {
			other = m.ID
			break
		}
	}
	base := config.Routing{}
	for _, task := range core.Tasks {
		for _, tier := range core.Tiers {
			base.Rules = append(base.Rules, config.RouteRule{Task: task, Tier: tier, Primary: other, Effort: "low"})
		}
	}
	rt := base
	rt.Routes = append(append([]config.CustomRoute{}, base.Routes...), config.CustomRoute{Name: "taslak", Mode: "fallback", Models: []string{hiddenID}})
	if code, body := put(rt); code != 409 || !strings.Contains(body, hiddenID) {
		t.Fatalf("gizli model içeren özel yönlendirme reddedilmeli: %d %s", code, body)
	}
	rt = base
	rt.Rules = append([]config.RouteRule{}, base.Rules...)
	rt.Rules[0].Fallbacks = append(append([]string{}, rt.Rules[0].Fallbacks...), hiddenID)
	if code, _ := put(rt); code != 409 {
		t.Fatalf("kural zincirindeki gizli model reddedilmeli: %d", code)
	}
	if code, body := put(base); code != 200 {
		t.Fatalf("gizli model içermeyen kayıt geçmeli: %d %s", code, body)
	}
}
