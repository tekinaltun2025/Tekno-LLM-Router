package tui

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/tekinaltun/llm-router/internal/cli"
)

func TestTabSwitching(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	if hh.m.tab != tabDash {
		t.Fatal("must start on the dashboard")
	}
	for i, name := range []string{"Pano", "Anahtarlar", "Sağlayıcılar", "Yönlendirme", "İstekler", "Ayarlar"} {
		hh.press(string(rune('1' + i)))
		if hh.m.tab != tab(i) {
			t.Fatalf("key %d -> tab %d", i+1, hh.m.tab)
		}
		_ = name
	}
	hh.press("1")
	hh.press("tab")
	if hh.m.tab != tabKeys {
		t.Fatalf("tab: %d", hh.m.tab)
	}
	hh.press("shift+tab", "shift+tab")
	if hh.m.tab != numTabs-1 {
		t.Fatalf("shift+tab wrap: %d", hh.m.tab)
	}
	// sekmeye geçince o sekmenin verisi çekilir
	api.reset()
	hh.goTab(tabKeys)
	if api.count("People") != 1 {
		t.Fatalf("switching to keys must fetch people: %v", api.calls)
	}
	api.reset()
	hh.goTab(tabRequests)
	if api.count("Requests") != 1 {
		t.Fatalf("switching to requests must fetch requests: %v", api.calls)
	}
	// fare: sekme çubuğuna tıklama
	sp := hh.m.tabSpans()
	hh.send(tea.MouseClickMsg{X: sp[tabRouting][0] + 2, Y: 1, Button: tea.MouseLeft})
	if hh.m.tab != tabRouting {
		t.Fatalf("click on the tab bar: %d", hh.m.tab)
	}
	// yardım ve çıkış
	hh.press("?")
	hh.mustContain("Yönlendirme sekmesinin tuşları", "Her yerde")
	hh.press("esc")
	if hh.m.dlg != nil {
		t.Fatal("esc must close help")
	}
	hh.press("q")
	if !hh.quit {
		t.Fatal("q must quit")
	}
}

func TestKeysActions(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	hh.goTab(tabKeys)
	hh.mustContain("master [master]", "31 anahtar")

	// yeni anahtar: ad girişi -> CreatePerson -> anahtar bir kez gösterilir
	hh.press("n")
	hh.mustContain("Yeni anahtar", "API 1")
	for i := 0; i < 5; i++ {
		hh.press("backspace")
	}
	hh.typeText("canlı-deneme")
	hh.press("enter")
	if !api.called("CreatePerson:canlı-deneme") {
		t.Fatalf("create: %v", api.calls)
	}
	hh.mustContain("tk-created-key-0123456789", "kopyala")
	hh.press("esc")
	hh.mustNotContain("tk-created-key-0123456789")

	// duraklat: master harici ilk kişi (imleç 1)
	hh.press("down")
	hh.press("space")
	if !api.called("SetPersonEnabled:p0,false") {
		t.Fatalf("pause: %v", api.calls)
	}
	// duraklatılmış kişiyi sürdür (p3 duraklatılmış)
	hh.press("down", "down", "down")
	hh.press("space")
	if !api.called("SetPersonEnabled:p3,true") {
		t.Fatalf("resume: %v", api.calls)
	}

	// göster: anahtar yalnız pencere açıkken ekranda
	hh.press("g")
	if !api.called("RevealPersonKey:p3") {
		t.Fatalf("reveal: %v", api.calls)
	}
	hh.mustContain("tk-revealed-key-5555")
	hh.press("esc")
	hh.mustNotContain("tk-revealed-key-5555")

	// silme: iptal hiçbir şey yapmaz
	api.reset()
	hh.press("d")
	hh.mustContain("silinsin mi")
	hh.press("n")
	hh.press("d")
	hh.press("esc")
	hh.press("d", "enter") // Enter onay değildir
	if api.count("DeletePerson") != 0 || hh.m.dlg != nil && false {
		t.Fatalf("cancel must not delete: %v", api.calls)
	}
	hh.press("esc")
	hh.press("d", "y")
	if !api.called("DeletePerson:p3") {
		t.Fatalf("delete: %v", api.calls)
	}

	// yenile: onay ister
	api.reset()
	hh.press("x")
	hh.press("n")
	if api.count("ResetPersonKey") != 0 {
		t.Fatal("reset cancelled must not call")
	}
	hh.press("x", "y")
	if !api.called("ResetPersonKey:p3") {
		t.Fatalf("reset: %v", api.calls)
	}
	hh.mustContain("tk-reset-key-9999")
	hh.press("esc")

	// master: gösterir; r ile sıfırlama onay ister
	api.reset()
	hh.press("M")
	if !api.called("MasterKey:false") {
		t.Fatalf("master show: %v", api.calls)
	}
	hh.mustContain("tk-master-key-7777", "Master anahtar")
	hh.press("r")
	hh.mustContain("yenilensin mi")
	hh.press("n")
	if api.called("MasterKey:true") {
		t.Fatal("master reset must wait for confirmation")
	}
	hh.press("M", "r", "y")
	if !api.called("MasterKey:true") {
		t.Fatalf("master reset: %v", api.calls)
	}
}

func TestServerErrorReachesStatusLine(t *testing.T) {
	api := richAPI()
	api.errs["SetPersonEnabled"] = &cli.APIError{Status: 409, Message: "master anahtar duraklatılamaz"}
	hh := newHarness(t, api, 120, 35)
	hh.goTab(tabKeys)
	hh.press("space") // imleç master'da
	if st := hh.status(); !strings.Contains(st, "master anahtar duraklatılamaz") {
		t.Fatalf("status line: %q", st)
	}
	// başarı iletisi de aynı satıra
	delete(api.errs, "SetPersonEnabled")
	hh.press("down", "space")
	if st := hh.status(); !strings.Contains(st, "duraklatıldı") {
		t.Fatalf("ok status: %q", st)
	}
	// sağlayıcı testi: sağlayıcının kendi hata metni pencerede
	hh.goTab(tabProviders)
	hh.press("down", "down", "down") // "bad"
	hh.press("t")
	hh.mustContain("invalid api key provided (401)")
}

func TestProviderKeyNeverEchoed(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	hh.goTab(tabProviders)
	hh.press("down") // anahtarı olmayan sağlayıcı
	hh.press("k")
	secret := "sk-ÇOK-GİZLİ-anahtar-123456"
	for _, r := range secret {
		hh.send(tea.KeyPressMsg{Code: r, Text: string(r)})
		if strings.Contains(hh.m.Frame(), secret[:8]) || strings.Contains(hh.text(), "GİZLİ") {
			t.Fatal("secret echoed while typing")
		}
	}
	// yapıştırma da gösterilmez
	hh.send(tea.PasteMsg{Content: "PASTED-SECRET"})
	for _, w := range []string{"PASTED", "SECRET", "sk-", "123456"} {
		if strings.Contains(hh.m.Frame(), w) {
			t.Fatalf("secret fragment %q visible", w)
		}
	}
	hh.mustContain("•••")
	hh.press("enter")
	// API gizli değeri aldı, ekrana hiçbir yerde düşmedi
	var got string
	for _, c := range api.calls {
		if strings.HasPrefix(c, "SetProviderKey:") {
			got = c
		}
	}
	if !strings.Contains(got, secret) {
		t.Fatalf("API did not receive the key: %v", api.calls)
	}
	for _, w := range []string{"PASTED", "GİZLİ", "sk-ÇOK"} {
		if strings.Contains(hh.m.Frame(), w) || strings.Contains(hh.status(), w) {
			t.Fatalf("secret fragment %q visible after submit", w)
		}
	}
	// boş anahtar gönderilmez
	api.reset()
	hh.press("k", "enter")
	if api.count("SetProviderKey") != 0 {
		t.Fatal("empty key must not be sent")
	}
	// anahtar silme onay ister
	hh.press("K")
	hh.mustContain("silinsin mi")
	hh.press("n")
	if api.count("DeleteProviderKey") != 0 {
		t.Fatal("cancelled")
	}
	hh.press("K", "y")
	if api.count("DeleteProviderKey") != 1 {
		t.Fatal("delete key")
	}
}

func TestProviderActions(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	hh.goTab(tabProviders)
	hh.press("space")
	if !api.called("SetProviderEnabled:p1,false") {
		t.Fatalf("toggle provider: %v", api.calls)
	}
	hh.press("t")
	if !api.called("TestProvider:p1") {
		t.Fatalf("test: %v", api.calls)
	}
	hh.press("f")
	if !api.called("DiscoverProvider:p1") {
		t.Fatalf("discover: %v", api.calls)
	}
	// model listesine geç, filtrele, aç/kapat
	hh.press("enter")
	if hh.m.prov.focus != 1 {
		t.Fatal("enter must focus the model list")
	}
	hh.press("space") // ilk model (000) kapalıydı -> aç
	if !api.called("SetModelEnabled:p1/çok-uzun-model-kimliği-ığdır-000,true") {
		t.Fatalf("model toggle: %v", api.calls)
	}
	hh.press("/")
	hh.typeText("044")
	hh.press("enter")
	hh.mustContain("-044")
	hh.mustNotContain("-048")
	hh.press("space")
	if !api.called("SetModelEnabled:p1/çok-uzun-model-kimliği-ığdır-044,false") {
		t.Fatalf("filtered toggle: %v", api.calls)
	}
	hh.press("esc") // sol bölmeye dön
	if hh.m.prov.focus != 0 {
		t.Fatal("esc must return to providers")
	}
	// LM Studio anahtarsızdır ama isteğe bağlı anahtar kabul eder (ağdaki Magnitude): k pencere açar
	hh.press("down", "down", "k")
	if hh.m.dlg == nil {
		t.Fatal("key dialog must open for LM Studio (optional key)")
	}
	hh.press("esc")
	hh.mustContain("anahtar gerekmez")
}

func TestRoutingDraft(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	hh.goTab(tabRouting)
	hh.mustContain("Yönlendirmeler (12)", "Hızlı Yol")
	if hh.m.routingDirty() {
		t.Fatal("clean at start")
	}
	first := hh.m.curRoutes()[0].models
	// modellere geç, ilk modeli aşağı taşı (Shift+Aşağı)
	hh.press("enter", "shift+down")
	if !hh.m.routingDirty() {
		t.Fatal("move must make the draft dirty")
	}
	cur := hh.m.curRoutes()[0].models
	if cur[0] != first[1] || cur[1] != first[0] {
		t.Fatalf("move: %v vs %v", cur[:2], first[:2])
	}
	hh.mustContain("kaydedilmemiş değişiklik", "4 Yönlendirme*")
	if api.count("PutRouting") != 0 {
		t.Fatal("nothing may reach the server before s")
	}
	// geri al: tekrar yukarı taşıyınca taslak temizlenir
	hh.press("shift+up")
	if hh.m.routingDirty() {
		t.Fatal("undoing the move must clear the draft")
	}
	// K/J tuşları da taşır
	hh.press("J")
	if !hh.m.routingDirty() {
		t.Fatal("J must move")
	}
	// kaldır
	hh.press("d")
	if len(hh.m.curRoutes()[0].models) != len(first)-1 {
		t.Fatal("remove")
	}
	// ekle: seçici
	hh.press("a")
	hh.mustContain("Modeli ekle", "süzgeç")
	hh.typeText("kimliği-ığdır-006")
	hh.mustContain("-006")
	hh.press("enter")
	added := hh.m.curRoutes()[0].models
	if added[len(added)-1] != "lm/çok-uzun-model-kimliği-ığdır-006" || len(added) != len(first) {
		t.Fatalf("add: %v", added)
	}
	// aynı model ikinci kez eklenemez (aday listesinden düşer)
	hh.press("a")
	hh.typeText("kimliği-ığdır-006")
	hh.mustContain("Eklenebilecek açık model yok")
	hh.press("esc")

	// kaydet: tüm yönlendirme nesnesi korunarak yazılır
	hh.press("s")
	if api.count("PutRouting") != 1 {
		t.Fatalf("save: %v", api.calls)
	}
	p := api.putRouting
	if p["foo_unknown"] != "korunmalı" || p["default_tier"] != "dengeli" {
		t.Fatalf("unknown top-level fields lost: %v", p)
	}
	routes := p["routes"].([]any)
	if len(routes) != 12 {
		t.Fatalf("routes: %d", len(routes))
	}
	r0 := routes[0].(map[string]any)
	if r0["custom_field"] != "korunur" || r0["name"] != "Hızlı Yol" || r0["mode"] != "fallback" {
		t.Fatalf("route fields: %v", r0)
	}
	ms := r0["models"].([]any)
	if len(ms) != len(first) || ms[len(ms)-1] != "lm/çok-uzun-model-kimliği-ığdır-006" {
		t.Fatalf("route models: %v", ms)
	}
	rules := p["rules"].([]any)
	if rules[0].(map[string]any)["extra"] != "x" {
		t.Fatalf("rules lost fields: %v", rules)
	}
	if hh.m.routingDirty() {
		t.Fatal("draft must be clear after a successful save")
	}
	hh.mustNotContain("kaydedilmemiş değişiklik")
	hh.mustContain("Yönlendirme kaydedildi")
}

func TestRoutingDiscardAndGuards(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	hh.goTab(tabRouting)
	before := fmt.Sprint(hh.m.curRoutes()[0].models)
	hh.press("enter", "shift+down", "esc")
	if !hh.m.routingDirty() {
		t.Fatal("dirty")
	}
	// u: onay sonrası taslak atılır, sunucudaki hâl geri gelir
	hh.press("u")
	hh.mustContain("silinsin mi")
	hh.press("n")
	if !hh.m.routingDirty() {
		t.Fatal("cancelled discard must keep the draft")
	}
	hh.press("u", "y")
	if hh.m.routingDirty() || fmt.Sprint(hh.m.curRoutes()[0].models) != before {
		t.Fatal("discard must restore the server state")
	}

	// kirliyken sekme değiştirme sorar
	hh.press("enter", "shift+down", "esc")
	hh.press("2")
	if hh.m.tab != tabRouting || hh.m.dlg == nil {
		t.Fatal("leaving with a dirty draft must ask first")
	}
	hh.mustContain("Kaydedilmemiş yönlendirme değişiklikleri var")
	hh.press("n") // kal
	if hh.m.tab != tabRouting || hh.m.dlg != nil || !hh.m.routingDirty() {
		t.Fatal("stay must keep tab and draft")
	}
	hh.press("2", "d") // at ve devam
	if hh.m.tab != tabKeys || hh.m.routingDirty() {
		t.Fatalf("discard+leave: tab=%d dirty=%v", hh.m.tab, hh.m.routingDirty())
	}
	if api.count("PutRouting") != 0 {
		t.Fatal("discard must not save")
	}

	// kaydet ve devam
	hh.goTab(tabRouting)
	hh.press("enter", "shift+down", "esc", "3", "s")
	if api.count("PutRouting") != 1 || hh.m.tab != tabProviders {
		t.Fatalf("save+leave: puts=%d tab=%d", api.count("PutRouting"), hh.m.tab)
	}

	// çıkış da sorar
	hh.goTab(tabRouting)
	hh.press("enter", "shift+down", "esc", "q")
	if hh.quit || hh.m.dlg == nil {
		t.Fatal("quit with a dirty draft must ask")
	}
	hh.press("n")
	if hh.quit {
		t.Fatal("stay")
	}
	hh.press("ctrl+c") // soru açık değilken Ctrl+C de sorar
	if hh.quit || hh.m.dlg == nil {
		t.Fatal("ctrl+c must ask too")
	}
	hh.press("ctrl+c") // soru açıkken ikinci Ctrl+C zorla çıkar
	if !hh.quit {
		t.Fatal("second ctrl+c must quit")
	}
	// kaydet ve çık
	hh2 := newHarness(t, richAPI(), 120, 35)
	hh2.goTab(tabRouting)
	hh2.press("enter", "shift+down", "esc", "q", "s")
	if !hh2.quit || hh2.api.count("PutRouting") != 1 {
		t.Fatalf("save and quit: quit=%v puts=%d", hh2.quit, hh2.api.count("PutRouting"))
	}
}

func TestRoutingRouteActions(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	hh.goTab(tabRouting)
	// yeni yönlendirme: geçersiz ad reddedilir, geçerli ad taslağa girer
	hh.press("n")
	hh.typeText("kötü/ad")
	hh.press("enter")
	hh.mustContain("Geçersiz ad")
	hh.press("n")
	hh.typeText("Yeni Yol")
	hh.press("enter")
	rs := hh.m.curRoutes()
	if len(rs) != 13 || rs[12].name != "Yeni Yol" || !hh.m.routingDirty() {
		t.Fatalf("new route: %d", len(rs))
	}
	if hh.m.rt.sel.cur != 12 {
		t.Fatal("new route must be selected")
	}
	// aynı ad reddedilir
	hh.press("n")
	hh.typeText("Yeni Yol")
	hh.press("enter")
	hh.mustContain("zaten var")
	hh.press("esc")
	// mod döngüsü
	hh.press("o")
	if hh.m.curRoutes()[12].mode != "round_robin" {
		t.Fatalf("mode: %s", hh.m.curRoutes()[12].mode)
	}
	hh.press("o", "o", "o")
	if hh.m.curRoutes()[12].mode != "fallback" {
		t.Fatal("mode cycle")
	}
	// yeniden adlandırma: kural başvurusu taşınır
	hh.press("home")
	hh.press("e")
	for i := 0; i < 10; i++ {
		hh.press("backspace")
	}
	hh.typeText("Süper Yol")
	hh.press("enter")
	if hh.m.curRoutes()[0].name != "Süper Yol" {
		t.Fatal("rename")
	}
	hh.press("s")
	rules := api.putRouting["rules"].([]any)
	if rules[0].(map[string]any)["primary"] != "Süper Yol" {
		t.Fatalf("rename must move rule references: %v", rules)
	}
	// silme onay ister
	api.reset()
	hh.press("d")
	hh.press("n")
	if len(hh.m.curRoutes()) != 13 {
		t.Fatal("cancelled delete")
	}
	hh.press("d", "y")
	if len(hh.m.curRoutes()) != 12 || !hh.m.routingDirty() {
		t.Fatal("delete goes into the draft")
	}
	// varsayılan kalite hemen kaydedilir
	hh.press("t")
	if !api.called("PutDefaultTier:en-iyi") {
		t.Fatalf("tier: %v", api.calls)
	}
}

func TestConfigEventWhileDirtyShowsNotice(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	hh.goTab(tabRouting)
	hh.press("enter", "shift+down", "esc")
	hh.mustContain("kaydedilmemiş değişiklik")
	// başka yerde yönlendirme değişti
	// sunucudaki yönlendirmenin kopyası başka yerde değişir (modelin tuttuğu nesneye dokunmadan)
	old := api.routing.Routing
	nr := map[string]any{}
	for k, v := range old {
		nr[k] = v
	}
	var nroutes []any
	for i, r := range old["routes"].([]any) {
		rm := map[string]any{}
		for k, v := range r.(map[string]any) {
			rm[k] = v
		}
		if i == 3 {
			rm["name"] = "başkası-değiştirdi"
		}
		nroutes = append(nroutes, rm)
	}
	nr["routes"] = nroutes
	api.routing = cli.RoutingInfo{Routing: nr, DefaultTier: "dengeli"}
	hh.send(eventMsg{typ: "config"})
	hh.mustContain("başka yerde değişti")
	if !hh.m.routingDirty() {
		t.Fatal("the draft must survive the notice")
	}
	// u: yeniden yükler
	hh.press("u", "y")
	hh.mustNotContain("başka yerde değişti")
	found := false
	for _, r := range hh.m.curRoutes() {
		if r.name == "başkası-değiştirdi" {
			found = true
		}
	}
	if !found {
		t.Fatal("reload must show the other change")
	}
}

func TestRequestsFilterErrorsAndLive(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	hh.goTab(tabRequests)
	hh.mustContain("300 kayıt")
	// yalnız hatalar
	hh.press("e")
	hh.mustContain("yalnız hatalar", "75 kayıt")
	hh.press("e")
	hh.mustContain("300 kayıt")
	// metin süzgeci: model ya da anahtar adı
	hh.press("/")
	hh.typeText("adı-7")
	hh.press("enter")
	if n := len(hh.m.rqView()); n != 15 {
		t.Fatalf("filter: %d", n)
	}
	hh.mustContain("süzgeç: adı-7")
	hh.press("esc")
	hh.mustContain("300 kayıt")

	// canlı ekleme: imleç ilk satırdayken en üste girer
	rec := req("canli-1", "ok", "yeni-model-x", "Canlı", 0)
	hh.send(eventMsg{typ: "request", data: mustJSON(rec)})
	if hh.m.rqView()[0].ID != "canli-1" || len(hh.m.reqs) != reqFetchLimit {
		t.Fatal("live insert at the top")
	}
	hh.mustContain("yeni-model-x")
	// aşağı inince liste kıpırdamaz, "duraklatıldı, N yeni" çıkar
	hh.press("down", "down", "down")
	topBefore := hh.m.rqView()[0].ID
	hh.send(eventMsg{typ: "request", data: mustJSON(req("canli-2", "ok", "yeni-model-y", "Canlı", 0))})
	hh.send(eventMsg{typ: "request", data: mustJSON(req("canli-3", "error", "yeni-model-z", "Canlı", 0))})
	if hh.m.rqView()[0].ID != topBefore {
		t.Fatal("list must not move while scrolled down")
	}
	hh.mustContain("duraklatıldı, 2 yeni")
	hh.mustNotContain("yeni-model-y")
	// aynı kayıt iki kez gelirse tekrarlanmaz
	hh.send(eventMsg{typ: "request", data: mustJSON(req("canli-2", "ok", "yeni-model-y", "Canlı", 0))})
	hh.mustContain("duraklatıldı, 2 yeni")
	// en üste dönünce bekleyenler girer (yeniden eskiye)
	hh.press("home")
	hh.mustNotContain("duraklatıldı")
	v := hh.m.rqView()
	if v[0].ID != "canli-3" || v[1].ID != "canli-2" || v[2].ID != "canli-1" {
		t.Fatalf("order after flush: %s %s %s", v[0].ID, v[1].ID, v[2].ID)
	}
	// hata süzgeci açıkken uymayan canlı kayıt işaret saymaz
	hh.press("e")
	hh.press("down")
	hh.send(eventMsg{typ: "request", data: mustJSON(req("canli-4", "ok", "x", "Canlı", 0))})
	hh.mustNotContain("duraklatıldı")
	// detay penceresi
	hh.press("home", "enter")
	if !api.called("Request:" + hh.m.rqView()[0].ID) {
		t.Fatalf("detail: %v", api.calls)
	}
	hh.mustContain("İstek ayrıntısı", "Denemeler", "rate_limit")
}

func TestSettings(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	hh.goTab(tabSettings)
	hh.mustContain("Dil", "Türkçe (tr)", "Varsayılan kalite", "Hakkında", "yerel jeton dosyası")
	// dil: Enter -> PutSettings; metinler hemen İngilizceye döner
	api.me.Language = "en"
	api.ov.Language = "en"
	hh.press("enter")
	if !api.called("PutSettings:map[language:en]") {
		t.Fatalf("language: %v", api.calls)
	}
	hh.mustContain("Settings", "Language", "English (en)", "Default quality", "About")
	hh.mustNotContain("Ayarlar", "Hakkında")
	if hh.m.tr.Lang() != "en" {
		t.Fatal("translator not switched")
	}
	// kalite döngüsü
	hh.press("down", "enter")
	if !api.called("PutDefaultTier:en-iyi") {
		t.Fatalf("tier: %v", api.calls)
	}
	// paylaşım kapatma: onay şart
	hh.press("down")
	api.reset()
	hh.press("enter")
	hh.mustContain("Turn network sharing off?")
	hh.press("n")
	if api.count("SharingOff") != 0 {
		t.Fatal("cancel")
	}
	hh.press("enter", "y")
	if api.count("SharingOff") != 1 {
		t.Fatal("sharing off")
	}
}

func TestSettingsPassword(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	hh.goTab(tabSettings)
	hh.press("down", "down", "down", "enter")
	hh.mustContain("Mevcut parola", "Yeni parola", "yineleyin")
	hh.typeText("eskiparola-12345")
	hh.press("tab")
	hh.typeText("yeniparola-98765")
	hh.press("tab")
	hh.typeText("yanlis-tekrar-000")
	for _, w := range []string{"eskiparola", "yeniparola", "yanlis"} {
		hh.mustNotContain(w)
	}
	hh.press("enter")
	hh.mustContain("eşleşmiyor")
	if api.count("ChangePassword") != 0 {
		t.Fatal("mismatch must not call")
	}
	// kısa parola
	setForm := func(vals ...string) {
		for i, v := range vals {
			hh.m.dlg.inputs[i].set(v)
		}
		hh.m.dlg.focus = len(vals) - 1
	}
	setForm("eskiparola-12345", "kisa", "kisa")
	hh.press("enter")
	hh.mustContain("en az 6 karakter olmalı")
	// aynı parola
	setForm("eskiparola-12345", "eskiparola-12345", "eskiparola-12345")
	hh.press("enter")
	hh.mustContain("eskisinden farklı")
	// geçerli
	setForm("eskiparola-12345", "yeniparola-98765", "yeniparola-98765")
	hh.press("enter")
	if !api.called("ChangePassword:eskiparola-12345,yeniparola-98765") {
		t.Fatalf("change password: %v", api.calls)
	}
	hh.mustNotContain("eskiparola", "yeniparola")
	hh.mustContain("Yönetim parolası değiştirildi")
	// yanlış mevcut parola: pencere not ile geri gelir
	api.errs["ChangePassword"] = &cli.APIError{Status: 401, Message: "wrong password"}
	hh.press("enter")
	hh.typeText("x")
	hh.press("tab")
	hh.typeText("yeniparola-98765")
	hh.press("tab")
	hh.typeText("yeniparola-98765")
	hh.press("enter")
	hh.mustContain("Mevcut parola yanlış")
}

func TestSettingsBackup(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	dir := t.TempDir()
	hh.goTab(tabSettings)
	hh.press("down", "down", "down", "down", "enter")
	hh.mustContain("DİKKAT", "tekno-llm-router-")
	hh.press("ctrl+u")
	hh.typeText(dir + "/yedek.json")
	hh.press("enter")
	if api.count("ExportBackup") != 1 {
		t.Fatalf("export: %v", api.calls)
	}
	hh.mustContain("Yedek yazıldı")
	st := fileStat(t, dir+"/yedek.json")
	if st&0o077 != 0 {
		t.Fatalf("backup file mode %o must be 0600", st)
	}
	// var olan dosya: önce sorar
	api.reset()
	hh.press("enter")
	hh.press("ctrl+u")
	hh.typeText(dir + "/yedek.json")
	hh.press("enter")
	hh.mustContain("dosya zaten var")
	if api.count("ExportBackup") != 0 {
		t.Fatal("must ask before overwriting")
	}
	hh.press("n")
	hh.press("enter")
	hh.press("ctrl+u")
	hh.typeText(dir + "/yedek.json")
	hh.press("enter", "y")
	if api.count("ExportBackup") != 1 {
		t.Fatal("overwrite after confirm")
	}
}

func TestSettingsBackupImport(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/yedek.json", []byte("\ufeff"+`{"format":"tekno-llm-router-backup","config":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/baska.json", []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	hh.goTab(tabSettings)
	hh.press("down", "down", "down", "down", "down", "enter")
	hh.typeText(dir + "/yok.json")
	hh.press("enter")
	if api.count("ImportBackup") != 0 {
		t.Fatal("missing file must not be sent")
	}
	hh.press("esc", "enter")
	hh.typeText(dir + "/baska.json")
	hh.press("enter")
	if api.count("ImportBackup") != 0 {
		t.Fatal("foreign file must not be sent")
	}
	hh.mustContain("geçerli bir yedek dosyası değil")
	hh.press("esc", "enter")
	hh.typeText(dir + "/yedek.json")
	hh.press("enter")
	if api.count("ImportBackup") != 1 || api.importMode != "merge" {
		t.Fatalf("import: %v %q", api.calls, api.importMode)
	}
	hh.mustContain("İçe aktarıldı")
	// tamamen geri yükle: onaysız gönderilmez
	hh.press("down", "enter")
	hh.typeText(dir + "/baska.json")
	hh.press("enter")
	hh.mustContain("geçerli bir yedek dosyası değil")
	hh.press("y") // onay penceresi açılmamalı: harf yalnız yol alanına yazılır
	if api.count("ImportBackup") != 1 {
		t.Fatal("invalid file must not reach the confirm step")
	}
	hh.press("esc", "enter")
	hh.typeText(dir + "/yedek.json")
	hh.press("enter")
	if api.count("ImportBackup") != 1 {
		t.Fatal("replace must ask first")
	}
	hh.press("y")
	if api.count("ImportBackup") != 2 || api.importMode != "replace" {
		t.Fatalf("replace: %v %q", api.calls, api.importMode)
	}
}

func TestDashboardMetricAndDetail(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	hh.mustContain("Günlük istek", "Bugün istek", "Modeller (bu ay)", "Anahtarlar (bu ay)", "Son istekler", "Paylaşım: network")
	hh.press("m")
	hh.mustContain("Günlük token")
	hh.press("m")
	hh.mustContain("Günlük hata")
	hh.press("m")
	hh.mustContain("Günlük istek")
	// ayrıntı
	hh.press("down", "enter")
	if !api.called("Request:r1") {
		t.Fatalf("detail: %v", api.calls)
	}
	hh.mustContain("İstek ayrıntısı")
	// dikkat satırı: çalışan sağlayıcı yok
	api2 := richAPI()
	for i := range api2.provs {
		api2.provs[i].Provider["enabled"] = false
	}
	hh2 := newHarness(t, api2, 120, 35)
	hh2.mustContain("Çalışan sağlayıcı yok")
	// sağlık sorunu
	api3 := richAPI()
	api3.ov.Health = []cli.HealthRow{{ModelID: api3.models[0].ID(), Failures: 3, DisabledUntil: time.Now().Add(time.Hour)}}
	hh3 := newHarness(t, api3, 120, 35)
	hh3.mustContain("Sağlık sorunu", "Çok Uzun Sağlayıcı Adı")
	// paylaşım hatası
	api4 := richAPI()
	api4.ov.SharingError = "tünel kurulamadı"
	hh4 := newHarness(t, api4, 120, 35)
	hh4.mustContain("Paylaşım başarısız: tünel kurulamadı")
}

func TestConnectionIndicatorAndSessionLoss(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	hh.mustContain("bağlı")
	hh.send(streamMsg{connected: false})
	hh.mustContain("yeniden bağlanıyor")
	hh.send(streamMsg{connected: true, reconnected: true})
	hh.mustContain("● bağlı")
	// bağlantı hatası ile biten yenileme göstergeyi çevirir, başarılı olan geri getirir
	api.errs["People"] = &cli.ConnError{URL: "x", Err: errors.New("refused")}
	hh.goTab(tabKeys)
	hh.mustContain("yeniden bağlanıyor")
	delete(api.errs, "People")
	hh.press("r")
	hh.mustContain("● bağlı")
	// oturum yenilenemedi: kalıcı uyarı, parola istemi yok
	api.errs["People"] = &cli.LoginError{Msg: "no credentials"}
	hh.press("r")
	hh.mustContain("Oturum süresi doldu ve yenilenemedi", "oturum düştü")
	delete(api.errs, "People")
	hh.send(streamMsg{lost: true})
	hh.mustContain("çıkıp yeniden açın")
}

func TestAutoLanguageFollowsServer(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	hh.mustContain("Pano")
	api.ov.Language = "en"
	hh.send(eventMsg{typ: "config"})
	hh.mustContain("Dashboard")
	// --lang ile sabitlenmişse sunucu dili ezmez
	api2 := richAPI()
	hh2 := newHarness(t, api2, 120, 35)
	hh2.m.langFixed = true
	api2.ov.Language = "en"
	hh2.send(eventMsg{typ: "config"})
	hh2.mustContain("Pano")
}

func mustJSON(r cli.RequestRecord) []byte {
	b, err := jsonMarshal(r)
	if err != nil {
		panic(err)
	}
	return b
}

func TestMouseRowsWheelAndDashboardScroll(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	click := func(x, y int) { hh.send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}) }
	wheel := func(b tea.MouseButton) { hh.send(tea.MouseWheelMsg{X: 10, Y: 10, Button: b}) }

	// anahtarlar: satıra tıklama seçer, tekerlek kaydırır
	hh.goTab(tabKeys)
	click(5, hdrRows+keysTop+4)
	if hh.m.keys.l.cur != 4 {
		t.Fatalf("click on key row: cur=%d", hh.m.keys.l.cur)
	}
	wheel(tea.MouseWheelDown)
	if hh.m.keys.l.off != 3 {
		t.Fatalf("wheel down: off=%d", hh.m.keys.l.off)
	}
	wheel(tea.MouseWheelUp)
	if hh.m.keys.l.off != 0 {
		t.Fatalf("wheel up: off=%d", hh.m.keys.l.off)
	}

	// istekler: satır tıklama; ilk satıra tıklayınca bekleyenler akar
	hh.goTab(tabRequests)
	click(5, hdrRows+reqTop+2)
	if hh.m.rq.l.cur != 2 {
		t.Fatalf("request click: %d", hh.m.rq.l.cur)
	}

	// sağlayıcılar: soldaki listeye tıklama sağlayıcı seçer; sağdaki modele tıklama odağı taşır
	hh.goTab(tabProviders)
	click(5, hdrRows+1+2)
	if hh.m.prov.l.cur != 2 {
		t.Fatalf("provider click: %d", hh.m.prov.l.cur)
	}
	pv, _ := hh.m.selectedProvider()
	click(60, hdrRows+len(hh.m.provDetail(pv, 1))+3+1)
	if hh.m.prov.focus != 1 || hh.m.prov.ml.cur != 1 {
		t.Fatalf("model click: focus=%d cur=%d", hh.m.prov.focus, hh.m.prov.ml.cur)
	}

	// yönlendirme: yönlendirme satırına tıklama
	hh.goTab(tabRouting)
	click(5, hdrRows+3+3)
	if hh.m.rt.sel.cur != 3 || hh.m.rt.focus != 0 {
		t.Fatalf("route click: %d", hh.m.rt.sel.cur)
	}

	// ayarlar: satıra tıklama
	hh.goTab(tabSettings)
	click(5, hdrRows+2+3)
	if hh.m.set.l.cur != 3 {
		t.Fatalf("settings click: %d", hh.m.set.l.cur)
	}
	// diyalog açıkken tıklama arka planı etkilemez
	hh.press("enter")
	click(5, hdrRows+2)
	if hh.m.set.l.cur != 3 {
		t.Fatal("clicks must not reach the background while a dialog is open")
	}
	hh.press("esc")

	// pano: küçük ekranda sayfa kayar, kaydırma çubuğu görünür, imleç görünür kalır
	hh2 := newHarness(t, richAPI(), 80, 24)
	lay := hh2.m.dashLayout()
	if len(lay.scroll) <= lay.viewH {
		t.Fatalf("80x24 dashboard should need scrolling (%d lines, view %d)", len(lay.scroll), lay.viewH)
	}
	if !strings.Contains(hh2.m.Frame(), "█") {
		t.Fatal("scroll thumb missing")
	}
	hh2.press("pgdown", "pgdown", "pgdown")
	hh2.mustContain("Son istekler")
	hh2.press("down", "down", "down")
	if hh2.m.dash.cur != 3 {
		t.Fatalf("dashboard cursor: %d", hh2.m.dash.cur)
	}
	line := hh2.m.dash.off + 0
	_ = line
	hh2.press("home")
	if hh2.m.dash.off != 0 {
		t.Fatal("home must scroll to the top")
	}
	// imleci aşağı taşımak sayfayı imlece kaydırır
	hh2.press("down")
	lay = hh2.m.dashLayout()
	if cl := lay.recentTop + hh2.m.dash.cur; cl < hh2.m.dash.off || cl >= hh2.m.dash.off+lay.viewH {
		t.Fatalf("cursor line %d outside the view [%d,%d)", cl, hh2.m.dash.off, hh2.m.dash.off+lay.viewH)
	}
}

// İlk kurulum: parola henüz yokken TUI açılışta "parolayı belirle" formunu gösterir; mevcut parola
// sorulmaz, uyuşmayan/kısa parola reddedilir, geçerli parola Setup ile gider.
func TestFirstRunSetupDialog(t *testing.T) {
	api := richAPI()
	api.me.SetupRequired = true
	hh := newHarness(t, api, 120, 35)
	hh.mustContain("Yönetim parolasını belirle", "İlk kurulum")
	hh.mustNotContain("Mevcut parola")
	setForm := func(vals ...string) {
		for i, v := range vals {
			hh.m.dlg.inputs[i].set(v)
		}
		hh.m.dlg.focus = len(vals) - 1
	}
	setForm("ilk-kurulum-parolasi-1", "baska-bir-parola-0000")
	hh.press("enter")
	hh.mustContain("eşleşmiyor")
	setForm("kisa", "kisa")
	hh.press("enter")
	hh.mustContain("en az 6 karakter")
	if api.count("Setup") != 0 {
		t.Fatalf("geçersiz form Setup çağırmamalı: %v", api.calls)
	}
	setForm("ilk-kurulum-parolasi-1", "ilk-kurulum-parolasi-1")
	hh.press("enter")
	if !api.called("Setup:ilk-kurulum-parolasi-1") {
		t.Fatalf("Setup çağrılmalı: %v", api.calls)
	}
	hh.mustNotContain("ilk-kurulum")
	hh.mustContain("Yönetim parolası belirlendi")
	if hh.m.me.SetupRequired {
		t.Fatal("kurulumdan sonra SetupRequired kapanmalı")
	}
}
