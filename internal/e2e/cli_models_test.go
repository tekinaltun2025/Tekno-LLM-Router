package e2e

import (
	"strings"
	"testing"
)

// CLI: models hide / unhide / remove / add ve providers subscription,
// web'deki 4.2.3–4.2.5 özellikleriyle aynı sunucu uçlarını kullanır.
func TestCLIModelHideUnhideRemoveAdd(t *testing.T) {
	f := newCLIFix(t, true)

	// gizle: model kapanır, katalogda kalır, varsayılan listede görünmez
	contains(t, f.ok("models", "hide", "fake-alt"), "Model hidden: fake-alt")
	m, ok := f.h.app.Config().Model("fake-alt")
	if !ok || !m.Hidden || m.Enabled {
		t.Fatalf("gizle sonrası model: %+v ok=%v", m, ok)
	}
	out := f.ok("models")
	if strings.Contains(out, "fake-alt") {
		t.Errorf("gizli model varsayılan listede görünmemeli:\n%s", out)
	}
	contains(t, out, "1 hidden models")
	// --hidden yalnız gizlileri, --all hepsini (gizli durumuyla) gösterir
	hid := f.ok("models", "--hidden")
	contains(t, hid, "fake-alt", "hidden")
	if strings.Contains(hid, "fake-cheap") {
		t.Errorf("--hidden yalnız gizli modelleri göstermeli:\n%s", hid)
	}
	contains(t, f.ok("models", "--all"), "fake-alt", "hidden")
	// sağlayıcı listesindeki sayaç gizli modeli saymaz (fake-openai: 1 model kaldı)
	contains(t, f.ok("providers"), "fake-openai", "1/1")
	// tekrar gizlemek zararsızdır (sunucu tarafı idempotent); olmayan model hata
	f.ok("models", "hide", "fake-alt")
	_, errb := f.expectCode(1, "models", "hide", "yok/yok")
	contains(t, errb, "bulunamadı") // sunucunun mesajı olduğu gibi gösterilir

	// gizli model enable ile açılamaz: önce unhide (sessizce gizlilikten çıkarmaz)
	_, ee := f.expectCode(1, "models", "enable", "fake-alt")
	contains(t, ee, "models unhide fake-alt")
	if m, _ := f.h.app.Config().Model("fake-alt"); !m.Hidden || m.Enabled {
		t.Fatalf("reddedilen enable modeli değiştirmemeli: %+v", m)
	}

	// geri getir: model açılır, görünür listeye döner
	contains(t, f.ok("models", "unhide", "fake-alt"), "Model restored: fake-alt")
	m, _ = f.h.app.Config().Model("fake-alt")
	if m.Hidden || !m.Enabled {
		t.Fatalf("geri getirme sonrası model: %+v", m)
	}
	contains(t, f.ok("models"), "fake-alt")
	// gizli olmayanı geri getirmek hata
	f.expectCode(1, "models", "unhide", "fake-alt")

	// JSON çıktısı
	j := f.json("models", "hide", "fake-alt")
	if j["ok"] != true || j["id"] != "fake-alt" {
		t.Fatalf("hide --json: %v", j)
	}
	f.ok("models", "unhide", "fake-alt")

	// kalıcı sil: onay ister (terminalsiz ve --yes yok → kullanım hatası 2)
	f.expectCode(2, "models", "remove", "fake-alt")
	if _, still := f.h.app.Config().Model("fake-alt"); !still {
		t.Fatal("onaysız silme modeli silmemeli")
	}
	contains(t, f.ok("models", "remove", "fake-alt", "--yes"), "permanently deleted: fake-alt")
	if _, still := f.h.app.Config().Model("fake-alt"); still {
		t.Fatal("remove sonrası model katalogda kalmamalı")
	}
	if got := f.h.app.Config().RemovedModels["fake-openai"]; len(got) != 1 || got[0] != "fake-alt" {
		t.Fatalf("silinenler kaydı: %v", f.h.app.Config().RemovedModels)
	}

	// elle ekle: silinen model geri gelir; çift ekleme ve bilinmeyen sağlayıcı reddedilir
	contains(t, f.ok("models", "add", "fake-openai", "fake-alt", "--name", "Alt Model"), "Model added")
	var added bool
	for _, md := range f.h.app.Config().Models {
		if md.ProviderID == "fake-openai" && md.UpstreamID == "fake-alt" {
			added = md.DisplayName == "Alt Model" && md.Enabled && !md.Hidden
		}
	}
	if !added {
		t.Fatalf("elle eklenen model beklenen alanlarda değil: %+v", f.h.app.Config().Models)
	}
	if got := f.h.app.Config().RemovedModels["fake-openai"]; len(got) != 0 {
		t.Fatalf("elle ekleme silinenler kaydından çıkarmalı: %v", got)
	}
	f.expectCode(1, "models", "add", "fake-openai", "fake-alt")
	f.expectCode(1, "models", "add", "yok", "x")
	f.expectCode(2, "models", "add", "fake-openai")
	f.expectCode(2, "models", "hide")
}

func TestCLIProviderSubscription(t *testing.T) {
	f := newCLIFix(t, true)
	// satır başına bak: Claude Code köprüsü her zaman abonelik sayılır, diğerleri değil
	rowOf := func(id string) string {
		for _, ln := range strings.Split(f.ok("providers"), "\n") {
			if strings.HasPrefix(ln, id) {
				return ln
			}
		}
		t.Fatalf("providers listesinde %s yok", id)
		return ""
	}
	contains(t, f.ok("providers"), "PLAN")
	contains(t, rowOf("claudecode"), "paid subscription")
	if strings.Contains(rowOf("fake-openai"), "paid subscription") {
		t.Errorf("başlangıçta abonelik işareti olmamalı: %s", rowOf("fake-openai"))
	}
	contains(t, f.ok("providers", "subscription", "fake-openai", "on"), "marked as a paid subscription")
	if p, _ := f.h.app.Config().Provider("fake-openai"); !p.Subscription {
		t.Fatal("abonelik bayrağı yazılmadı")
	}
	if p, _ := f.h.app.Config().Provider("fake-anthropic"); p.Subscription {
		t.Fatal("başka sağlayıcıya bulaşmamalı")
	}
	contains(t, rowOf("fake-openai"), "paid subscription")
	if strings.Contains(rowOf("fake-anthropic"), "paid subscription") {
		t.Errorf("işaret başka sağlayıcıya bulaşmamalı: %s", rowOf("fake-anthropic"))
	}
	// Claude Code köprüsü her zaman abonelik: kapatma reddedilir
	f.expectCode(1, "providers", "subscription", "claudecode", "off")
	j := f.json("providers", "subscription", "fake-openai", "off")
	if j["ok"] != true || j["subscription"] != false {
		t.Fatalf("subscription --json: %v", j)
	}
	if p, _ := f.h.app.Config().Provider("fake-openai"); p.Subscription {
		t.Fatal("abonelik bayrağı kapanmadı")
	}
	// diğer sağlayıcı alanları geri yazımda bozulmamalı
	if p, _ := f.h.app.Config().Provider("fake-openai"); !p.Enabled || p.BaseURL == "" || p.AuthStyle != "bearer" {
		t.Fatalf("sağlayıcı alanları bozuldu: %+v", p)
	}
	f.expectCode(2, "providers", "subscription", "fake-openai")
	f.expectCode(2, "providers", "subscription", "fake-openai", "belki")
	f.expectCode(1, "providers", "subscription", "yok", "on")
}
