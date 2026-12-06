package e2e

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
	"github.com/tekinaltun/llm-router/internal/secure"
	"github.com/tekinaltun/llm-router/internal/store"
)

// Bulut birincil + yerel yedek: yedek, kendi sağlayıcısının AllowPrivate değeriyle denenmeli.
func TestCloudPrimaryLocalFallback(t *testing.T) {
	h := newHarness(t, opts{})
	err := h.app.Update(func(c *config.Config) error {
		c.Providers = append(c.Providers, config.Provider{ID: "cloudish", Name: "Cloudish", Kind: "custom",
			BaseURL: "https://127.0.0.1:9/v1", OpenAIBaseURL: "https://127.0.0.1:9/v1", AuthStyle: "none",
			Enabled: true, AllowPrivate: false, SourceURL: "https://example.invalid", VerifiedAt: config.VerifiedAt})
		c.Models = append(c.Models, core.Model{ID: "cloudish/m", ProviderID: "cloudish", UpstreamID: "m",
			DisplayName: "m", ContextWindow: 100000, MaxOutput: 4096, Capabilities: []string{core.CapText, core.CapTools},
			Quality: core.TierEconomy, Speed: "fast", Enabled: true, SourceURL: "https://example.invalid",
			VerifiedAt: config.VerifiedAt, Price: core.Price{InputPerMTok: 1, OutputPerMTok: 1}})
		c.Routing.Routes = []config.CustomRoute{{Name: "mix", Models: []string{"cloudish/m", "fake-cheap"}, Mode: "fallback"}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	resp, body := h.post(t, "/v1/chat/completions", openAIBody("mix", false), nil)
	if resp.StatusCode != 200 {
		t.Fatalf("yerel yedek erişilemedi: %d %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if got := resp.Header.Get("X-LLM-Model-ID"); got != "fake-cheap" {
		t.Errorf("yanıtı veren model = %q, beklenen fake-cheap", got)
	}
}

// Ret ile yedeğe geçiş sağlayıcı eşzamanlılık yuvasını sızdırmamalı.
func TestRefusalFailoverReleasesConcurrencySlot(t *testing.T) {
	h := newHarness(t, opts{})
	_ = h.app.Update(func(c *config.Config) error {
		for i := range c.Providers {
			if c.Providers[i].ID == "fake-openai" {
				c.Providers[i].MaxConcurrency = 2
			}
		}
		return nil
	})
	h.fake.mu.Lock()
	h.fake.refuseModel = "fake-cheap"
	h.fake.mu.Unlock()
	for i := 1; i <= 3; i++ {
		r, b := h.post(t, "/v1/chat/completions", openAIBody("auto", false), nil)
		if r.StatusCode != 200 {
			t.Fatalf("istek %d: %d %s", i, r.StatusCode, strings.TrimSpace(string(b)))
		}
	}
	h.fake.mu.Lock()
	h.fake.refuseModel = ""
	h.fake.mu.Unlock()
	r, b := h.post(t, "/v1/chat/completions", openAIBody("fake-alt", false), nil)
	if r.StatusCode != 200 {
		t.Errorf("ret sonrası sağlıklı istek: %d %s", r.StatusCode, strings.TrimSpace(string(b)))
	}
}

// :countTokens üretim çalıştırmamalı; totalTokens dönmeli.
func TestGeminiCountTokensNoGeneration(t *testing.T) {
	h := newHarness(t, opts{})
	before := len(h.fake.requests())
	resp, body := h.post(t, "/v1beta/models/fake-cheap:countTokens", []byte(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`), nil)
	if n := len(h.fake.requests()) - before; n != 0 {
		t.Errorf(":countTokens %d yukarı akış isteği yaptı", n)
	}
	if resp.StatusCode != 200 {
		t.Fatalf("durum = %d %s", resp.StatusCode, body)
	}
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("geçersiz JSON: %v %s", err, body)
	}
	if v, ok := out["totalTokens"].(float64); !ok || v < 1 {
		t.Errorf("totalTokens yok ya da geçersiz: %s", body)
	}
	if resp.Header.Get("X-LLM-Estimated") != "1" {
		t.Errorf("X-LLM-Estimated başlığı yok")
	}
}

// Bilinmeyen Gemini eylemleri 404 dönmeli, yukarı akışa gitmemeli.
func TestGeminiUnknownActionNotFound(t *testing.T) {
	h := newHarness(t, opts{})
	for _, action := range []string{"embedContent", "batchEmbedContents"} {
		before := len(h.fake.requests())
		resp, body := h.post(t, "/v1beta/models/fake-cheap:"+action, []byte(`{"content":{"parts":[{"text":"hi"}]}}`), nil)
		if resp.StatusCode != 404 {
			t.Errorf("%s: durum = %d %s, beklenen 404", action, resp.StatusCode, body)
		}
		if n := len(h.fake.requests()) - before; n != 0 {
			t.Errorf("%s: %d yukarı akış isteği yapıldı", action, n)
		}
	}
}

// Fiyatı 0 (bilinmeyen) olan model, ücretsiz katman bayrağı yoksa anahtar sahiplerine de açık olmalı.
func TestZeroPriceModelAllowedForKeys(t *testing.T) {
	h := newHarness(t, opts{})
	_ = h.app.Update(func(c *config.Config) error {
		c.Models = append(c.Models, core.Model{ID: "fake-zero", ProviderID: "fake-openai", UpstreamID: "fake-zero",
			DisplayName: "zero", ContextWindow: 100000, MaxOutput: 4096, Capabilities: []string{core.CapText, core.CapTools},
			Quality: core.TierEconomy, Speed: "fast", Enabled: true, SourceURL: "https://example.invalid",
			VerifiedAt: config.VerifiedAt, Price: core.Price{}})
		return nil
	})
	key, _, _ := secure.APIKey()
	p := store.Person{ID: "p_zero", Name: "Zero", Kind: "app", KeyPrefix: "x", RateLimitPerMin: 600}
	if err := h.st.CreatePerson(p, secure.HashToken(key)); err != nil {
		t.Fatal(err)
	}
	r, b := h.post(t, "/v1/chat/completions", openAIBody("fake-zero", false), map[string]string{"Authorization": "Bearer " + key})
	if r.StatusCode != 200 {
		t.Errorf("anahtarlı istek: %d %s", r.StatusCode, strings.TrimSpace(string(b)))
	}
}
