package tui

import "testing"

func TestRouteFreeOnlyToggle(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	hh.goTab(tabRouting)
	first := func() map[string]any { return api.putRouting["routes"].([]any)[0].(map[string]any) }

	hh.press("F")
	if !hh.m.routingDirty() {
		t.Fatal("F taslağı kirletmeli")
	}
	hh.mustContain("yalnız ücretsiz")
	hh.press("s")
	if first()["free_only"] != true {
		t.Fatalf("free_only gönderilmedi: %v", first())
	}
	hh.press("o", "s") // başka bir düzenleme işareti korur
	if first()["free_only"] != true {
		t.Fatalf("mod değişince işaret düştü: %v", first())
	}
	hh.press("F", "s")
	if _, ok := first()["free_only"]; ok {
		t.Fatalf("kapatınca alan silinmeli: %v", first())
	}
}

func TestProviderAutoAddToggle(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	hh.goTab(tabProviders)
	pv, ok := hh.m.selectedProvider()
	if !ok {
		t.Fatal("sağlayıcı yok")
	}
	hh.press("N")
	if !api.called("SetProviderAutoAdd:" + pv.ID() + ":false") {
		t.Fatalf("kapatma çağrılmadı: %v", api.calls)
	}
	pv.Provider["no_auto_add"] = true // sunucu kaydetti
	hh.press("r")
	hh.mustContain("yeni model eklenmez")
	hh.press("N")
	if !api.called("SetProviderAutoAdd:" + pv.ID() + ":true") {
		t.Fatalf("açma çağrılmadı: %v", api.calls)
	}
}
