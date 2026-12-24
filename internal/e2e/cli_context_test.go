package e2e

import "testing"

// models context <kimlik> <n>: bağlam değerini yazar; 0 = bilinmiyor; bozuk değer reddedilir.
func TestCLIModelContext(t *testing.T) {
	f := newCLIFix(t, true)
	id := f.h.app.Config().Models[0].ID
	get := func() int64 {
		m, ok := f.h.app.Config().Model(id)
		if !ok {
			t.Fatal("model yok")
		}
		return m.ContextWindow
	}
	f.ok("models", "context", id, "131072")
	if got := get(); got != 131072 {
		t.Fatalf("bağlam %d", got)
	}
	f.ok("models", "context", id, "0")
	if got := get(); got != 0 {
		t.Fatalf("0 = bilinmiyor olmalı: %d", got)
	}
	f.expectCode(2, "models", "context", id, "abc")
	f.expectCode(2, "models", "context", id, "-5")
	if code, _, _ := f.run("models", "context", "yok/model", "1000"); code == 0 {
		t.Fatal("olmayan model hata vermeli")
	}
}
