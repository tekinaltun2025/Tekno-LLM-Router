package tui

import (
	"strings"
	"testing"
)

// provFirstModel, sağlayıcılar sekmesinde seçili sağlayıcının ilk görünür modelinin kimliğidir.
func provFirstModel(t *testing.T, hh *harness) string {
	t.Helper()
	ms := hh.m.provModels()
	if len(ms) == 0 {
		t.Fatal("seçili sağlayıcının modeli yok")
	}
	return ms[0].ID()
}

// Gizle → Gizlenenler görünümü → geri getir / kalıcı sil, web'deki 4.2.5 akışıyla aynıdır.
func TestProviderHideRestoreDelete(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	hh.goTab(tabProviders)
	id := provFirstModel(t, hh)
	before := len(hh.m.provModels())

	// Gizlenenler boşken H uyarı verir ve görünüm değişmez
	hh.press("H")
	if hh.m.prov.showHidden {
		t.Fatal("gizli model yokken Gizlenenler görünümü açılmamalı")
	}
	hh.mustContain("Gizlenmiş model yok")

	// − modeli gizler (onay penceresi yok: geri alınabilir)
	hh.press("enter", "-")
	if !api.called("HideModel:" + id) {
		t.Fatalf("hide çağrılmadı: %v", api.calls)
	}
	if hh.m.dlg != nil {
		t.Fatal("gizleme onay penceresi açmamalı")
	}

	// sunucu modeli gizledi gibi davran, yenile
	for _, md := range api.models {
		if md.ID() == id {
			md["hidden"], md["enabled"] = true, false
		}
	}
	hh.press("r")
	if got := len(hh.m.provModels()); got != before-1 {
		t.Fatalf("gizli model görünür listede kalmamalı: %d -> %d", before, got)
	}
	hh.mustContain("1 gizli")

	// H: Gizlenenler görünümü yalnız gizli modeli gösterir; − ve Space burada işlemez
	hh.press("H")
	if !hh.m.prov.showHidden {
		t.Fatal("H Gizlenenler görünümünü açmalı")
	}
	hh.mustContain("Gizlenenler", id)
	api.reset()
	hh.press("-", "space")
	if api.count("HideModel") != 0 || api.count("SetModelEnabled") != 0 {
		t.Fatalf("Gizlenenler görünümünde − ve Space işlememeli: %v", api.calls)
	}

	// kalıcı sil: x önce onay ister; hayır → çağrı yok, evet → RemoveModel
	hh.press("x")
	if hh.m.dlg == nil {
		t.Fatal("kalıcı silme onay istemeli")
	}
	hh.press("n")
	if api.count("RemoveModel") != 0 {
		t.Fatal("onay reddedilince silinmemeli")
	}
	hh.press("x", "y")
	if !api.called("RemoveModel:" + id) {
		t.Fatalf("remove çağrılmadı: %v", api.calls)
	}

	// u: geri getir (onaysız)
	api.reset()
	hh.press("u")
	if !api.called("UnhideModel:" + id) {
		t.Fatalf("unhide çağrılmadı: %v", api.calls)
	}
}

// Son gizli model geri gelince Gizlenenler görünümü kendiliğinden kapanır.
func TestHiddenViewClosesWhenEmpty(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	hh.goTab(tabProviders)
	id := provFirstModel(t, hh)
	for _, md := range api.models {
		if md.ID() == id {
			md["hidden"] = true
		}
	}
	hh.press("r", "H")
	if !hh.m.prov.showHidden {
		t.Fatal("görünüm açılmalı")
	}
	for _, md := range api.models {
		delete(md, "hidden")
	}
	hh.press("r")
	if hh.m.prov.showHidden {
		t.Fatal("gizli model kalmayınca görünüm kapanmalı")
	}
	if hh.m.prov.focus == 1 && len(hh.m.provModels()) == 0 {
		t.Fatal("boş listede odak model bölmesinde kalmamalı")
	}
}

// Kaydedilmemiş yönlendirme taslağı varken gizleme reddedilir (sunucu yönlendirmeleri değiştirir).
func TestHideBlockedByRoutingDraft(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	hh.goTab(tabRouting)
	hh.press("enter", "shift+down") // taslak oluştur
	if !hh.m.routingDirty() {
		t.Fatal("taslak kirli olmalı")
	}
	api.reset()
	// yönlendirmedeki x: onay → gizleme taslak yüzünden reddedilir
	hh.press("x", "y")
	if api.count("HideModel") != 0 {
		t.Fatalf("taslak varken gizlenmemeli: %v", api.calls)
	}
	hh.mustContain("önce kaydedin")
	// sağlayıcılar sekmesinde de aynı
	hh.goTab(tabProviders)
	hh.press("enter", "-")
	if api.count("HideModel") != 0 {
		t.Fatalf("taslak varken gizlenmemeli (sağlayıcılar): %v", api.calls)
	}
}

// Yönlendirmedeki x: vurgulu modeli onaydan sonra her yerden gizler.
func TestRoutingHideEverywhere(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	hh.goTab(tabRouting)
	hh.press("enter")
	want := hh.m.curRoutes()[hh.m.rt.sel.cur].models[hh.m.rt.ml.cur]
	hh.press("x")
	if hh.m.dlg == nil {
		t.Fatal("x onay istemeli")
	}
	hh.press("n")
	if api.count("HideModel") != 0 {
		t.Fatal("onay reddedilince gizlenmemeli")
	}
	hh.press("x", "y")
	if !api.called("HideModel:" + want) {
		t.Fatalf("hide çağrılmadı (%s): %v", want, api.calls)
	}
	if hh.m.routingDirty() {
		t.Fatal("gizleme yönlendirme taslağı oluşturmamalı")
	}
}

// a: listede çıkmayan modeli elle ekler; boş kimlik reddedilir; köprüye eklenemez.
func TestProviderAddModel(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	hh.goTab(tabProviders)
	hh.press("a")
	if hh.m.dlg == nil {
		t.Fatal("a form açmalı")
	}
	hh.press("enter", "enter") // boş kimlik
	if api.count("AddModel") != 0 {
		t.Fatal("boş kimlikle eklenmemeli")
	}
	hh.mustContain("boş olamaz")
	hh.press("a")
	hh.typeText("gizli-model-1")
	hh.press("enter")
	hh.typeText("Gizli Model")
	hh.press("enter")
	if !api.called("AddModel:p1,gizli-model-1,Gizli Model") {
		t.Fatalf("add çağrılmadı: %v", api.calls)
	}

	// Claude Code köprüsüne eklenemez
	for i, pv := range api.provs {
		if pv.ID() == "p2" {
			api.provs[i].Provider["kind"] = "claudecode"
		}
	}
	hh.press("r", "down", "a")
	if hh.m.dlg != nil {
		t.Fatal("köprüde form açılmamalı")
	}
	hh.mustContain("köprüsüne model eklenemez")
}

// p: "Ücretli abonelik" işaretini değiştirir; köprüde işlemez; ayrıntıda görünür.
func TestProviderSubscription(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	hh.goTab(tabProviders)
	hh.mustNotContain("ücretli abonelik")
	hh.press("p")
	if !api.called("SetProviderSubscription:p1,true") {
		t.Fatalf("abonelik açılmadı: %v", api.calls)
	}
	api.provs[0].Provider["subscription"] = true
	hh.press("r")
	hh.mustContain("plan: ücretli abonelik")
	api.reset()
	hh.press("p")
	if !api.called("SetProviderSubscription:p1,false") {
		t.Fatalf("abonelik kapanmadı: %v", api.calls)
	}

	api.provs[1].Provider["kind"] = "claudecode"
	hh.press("r", "down", "p")
	if api.count("SetProviderSubscription:p2") != 0 {
		t.Fatal("Claude Code köprüsünde abonelik işareti değişmemeli")
	}
	hh.mustContain("her zaman ücretli abonelik")
}

// Gizlenenler görünümü açıkken gizli modeli olmayan sağlayıcıya geçilince görünüm kapanır.
func TestHiddenViewClosesOnProviderChange(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	hh.goTab(tabProviders)
	id := provFirstModel(t, hh)
	for _, md := range api.models {
		if md.ID() == id {
			md["hidden"] = true
		}
	}
	hh.press("r", "H")
	if !hh.m.prov.showHidden {
		t.Fatal("görünüm açılmalı")
	}
	hh.press("down") // gizli modeli olmayan sonraki sağlayıcı
	if hh.m.prov.showHidden {
		t.Fatal("gizli modeli olmayan sağlayıcıya geçince Gizlenenler görünümü kapanmalı")
	}
	hh.mustNotContain("Gizlenenler (")
}

// Sağlayıcının bütün modelleri gizliyse boş liste "model yok; f ile keşfedin" demez.
func TestAllHiddenEmptyMessage(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	hh.goTab(tabProviders)
	first := hh.m.provModels()[0].ID()
	prov := strings.SplitN(first, "/", 2)[0]
	for _, md := range api.models {
		if md["provider_id"] == prov {
			md["hidden"] = true
		}
	}
	hh.press("r")
	hh.mustContain("tüm modeller gizli")
	hh.mustNotContain("f ile keşfedin")
}

// 80×24'te sağlayıcılar ipucu satırı yeni tuşları (a, p, H) düşürmez.
func TestProviderHintsKeepNewKeysNarrow(t *testing.T) {
	hh := newHarness(t, richAPI(), 80, 24)
	hh.goTab(tabProviders)
	hh.mustContain("a model ekle", "p abonelik", "H gizli")
}
