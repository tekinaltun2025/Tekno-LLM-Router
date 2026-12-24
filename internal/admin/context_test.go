package admin

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/tekinaltun/llm-router/internal/core"
)

// Sağlayıcı bağlam bildirmezse model 0 ("bilinmiyor") kaydedilir; eskiden 32K yazılıp
// büyük istekler "bağlam aşıldı" diye eleniyordu. Sonradan bildirilen değer doldurulur.
func TestUnknownContextStaysZeroAndIsFilledLater(t *testing.T) {
	app, srv := testApp(t)
	var ctxLen atomic.Int64
	up := jsonServer(t, func(w http.ResponseWriter, r *http.Request) {
		item := map[string]any{"id": "alpha"}
		if n := ctxLen.Load(); n > 0 {
			item["context_length"] = n
		}
		WriteJSON(w, 200, map[string]any{"data": []any{item}})
	})
	pointCustomTestAt(t, app, up.URL+"/v1")
	discover := func() core.Model {
		t.Helper()
		p, _ := app.Config().Provider("custom-test")
		if _, err := srv.discoverModels(context.Background(), p); err != nil {
			t.Fatal(err)
		}
		for _, m := range app.Config().Models {
			if m.ProviderID == "custom-test" && m.UpstreamID == "alpha" {
				return m
			}
		}
		t.Fatal("model yok")
		return core.Model{}
	}
	if m := discover(); m.ContextWindow != 0 || m.MaxOutput <= 0 {
		t.Fatalf("bilinmeyen bağlam 0, çıktı sınırı pozitif olmalı: ctx=%d out=%d", m.ContextWindow, m.MaxOutput)
	}
	ctxLen.Store(200000)
	if m := discover(); m.ContextWindow != 200000 {
		t.Fatalf("bildirilen bağlam doldurulmalı: %d", m.ContextWindow)
	}
}
