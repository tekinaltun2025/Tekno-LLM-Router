package e2e

import (
	"encoding/json"
	"testing"

	"github.com/tekinaltun/llm-router/internal/config"
)

// "Ücretli abonelik" işareti sağlayıcıyla birlikte kaydedilir ve geri okunur
// (arayüz bununla "ücretsiz" yerine "ücretli abonelik" gösterir).
func TestProviderSubscriptionFlagRoundTrip(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // keyring güvenliği
	f := newModelCheckFixture(t)
	if err := f.h.app.Update(func(c *config.Config) error {
		c.Providers = append(c.Providers, config.Provider{ID: "gx", Name: "GX Plan", Kind: "custom",
			BaseURL: "https://example.invalid/v4", OpenAIBaseURL: "https://example.invalid/v4", AuthStyle: "bearer",
			Enabled: false, SourceURL: "https://example.invalid", VerifiedAt: config.VerifiedAt})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	read := func() map[string]config.Provider {
		resp, b := adminDo(t, "GET", f.url+"/admin/api/providers", nil, f.cookies, f.csrf)
		if resp.StatusCode != 200 {
			t.Fatalf("liste: %d %s", resp.StatusCode, b)
		}
		var out struct {
			Providers []struct {
				Provider config.Provider `json:"provider"`
			} `json:"providers"`
		}
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatal(err)
		}
		m := map[string]config.Provider{}
		for _, x := range out.Providers {
			m[x.Provider.ID] = x.Provider
		}
		return m
	}
	if read()["gx"].Subscription {
		t.Fatal("varsayılan: abonelik işaretsiz olmalı")
	}
	var list []config.Provider
	for _, p := range f.h.app.Config().Providers {
		if p.ID == "gx" {
			p.Subscription = true
		}
		list = append(list, p)
	}
	resp, b := adminDo(t, "PUT", f.url+"/admin/api/providers", mustJSON(map[string]any{"providers": list}), f.cookies, f.csrf)
	if resp.StatusCode != 200 {
		t.Fatalf("kayıt: %d %s", resp.StatusCode, b)
	}
	if !read()["gx"].Subscription {
		t.Fatal("abonelik işareti kaydedilmedi/geri okunamadı")
	}
	// İşaret kaldırılınca geri döner.
	for i := range list {
		if list[i].ID == "gx" {
			list[i].Subscription = false
		}
	}
	if resp, b = adminDo(t, "PUT", f.url+"/admin/api/providers", mustJSON(map[string]any{"providers": list}), f.cookies, f.csrf); resp.StatusCode != 200 {
		t.Fatalf("kayıt: %d %s", resp.StatusCode, b)
	}
	if read()["gx"].Subscription {
		t.Fatal("işaret kaldırılamadı")
	}
}
