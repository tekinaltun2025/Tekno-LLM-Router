package tui

import "testing"

// w: seçili modelin bağlam değerini değiştirir (web'deki bağlam kutusunun karşılığı).
func TestProviderModelContextEdit(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	hh.goTab(tabProviders)
	id := provFirstModel(t, hh)
	hh.press("enter", "w")
	if hh.m.dlg == nil {
		t.Fatal("w form açmalı")
	}
	hh.press("ctrl+u")
	hh.typeText("abc")
	hh.press("enter")
	if api.count("SetModelContext") != 0 {
		t.Fatal("sayı olmayan değer gönderilmemeli")
	}
	hh.press("w", "ctrl+u")
	hh.typeText("131072")
	hh.press("enter")
	if !api.called("SetModelContext:" + id + ",131072") {
		t.Fatalf("bağlam kaydedilmedi: %v", api.calls)
	}
}
