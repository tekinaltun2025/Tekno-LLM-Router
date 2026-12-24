package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
)

// Kredisi bitmiş hesapta bağlantı testi ücretli modeli seçerse 402 alır ve sağlayıcı
// açılamaz. Fiyatlar bilinmiyorken de ücretsiz model seçilmeli.
func TestConnectionTestPrefersFreeModel(t *testing.T) {
	for _, tc := range []struct {
		name string
		free core.Model
	}{
		{"elle işaretli", core.Model{ID: "p/b", ProviderID: "p", UpstreamID: "vendor/b", Free: true}},
		{":free soneki", core.Model{ID: "p/b", ProviderID: "p", UpstreamID: "vendor/b:free"}},
		{"/free soneki", core.Model{ID: "p/b", ProviderID: "p", UpstreamID: "kilo-auto/free"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var asked string
			r := probeRegistry(t, func(w http.ResponseWriter, req *http.Request) {
				var body struct{ Model string }
				_ = json.NewDecoder(req.Body).Decode(&body)
				asked = body.Model
				if body.Model != tc.free.UpstreamID {
					w.WriteHeader(402)
					return
				}
				w.WriteHeader(200)
			})
			cfg := r.Cfg()
			cfg.Models = []core.Model{{ID: "p/a", ProviderID: "p", UpstreamID: "vendor/paid"}, tc.free}
			var p config.Provider = cfg.Providers[0]
			if _, err := r.TestConnectionWith(context.Background(), p); err != nil {
				t.Fatalf("ücretsiz model denenmeliydi, sorulan %q: %v", asked, err)
			}
		})
	}
}

// Kapalı ya da gizli ücretsiz model, açık bir model varken sınamada kullanılmaz.
func TestConnectionTestSkipsDisabledAndHidden(t *testing.T) {
	var asked string
	r := probeRegistry(t, func(w http.ResponseWriter, req *http.Request) {
		var body struct{ Model string }
		_ = json.NewDecoder(req.Body).Decode(&body)
		asked = body.Model
		w.WriteHeader(200)
	})
	cfg := r.Cfg()
	for _, hidden := range []bool{false, true} {
		cfg.Models = []core.Model{
			{ID: "p/off", ProviderID: "p", UpstreamID: "vendor/off:free", Hidden: hidden},
			{ID: "p/paid", ProviderID: "p", UpstreamID: "vendor/paid", Enabled: true},
		}
		if _, err := r.TestConnectionWith(context.Background(), cfg.Providers[0]); err != nil || asked != "vendor/paid" {
			t.Fatalf("gizli=%v: açık model denenmeliydi, sorulan %q: %v", hidden, asked, err)
		}
	}
}
