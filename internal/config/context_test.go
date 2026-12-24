package config

import (
	"path/filepath"
	"testing"

	"github.com/tekinaltun/llm-router/internal/core"
)

// 4.5.2: bağlamı bilinmeyen model 0 olabilir; eski sürümlerin yazdığı 32768 varsayılanı
// bir kez 0'a çekilir, kullanıcının sonradan yazdığı değer korunur.
func TestContextVersion3Migration(t *testing.T) {
	c := Default()
	c.Version = 2
	add := func(id, note string, ctx int64) {
		m := c.Models[0]
		m.ID, m.UpstreamID, m.Notes, m.ContextWindow, m.MaxOutput = id, id, note, ctx, 4096
		c.Models = append(c.Models, m)
	}
	add("x/disc", "Discovered from X /v1/models.", 32768)
	add("x/manual", "Added manually.", 32768)
	add("x/reported", "Discovered from X /v1/models.", 65536)
	add("x/catalog", "seçilmiş katalog kaydı", 32768)
	c.Normalize()
	ctxOf := func(c *Config, id string) int64 {
		t.Helper()
		m, ok := c.Model(id)
		if !ok {
			t.Fatalf("model yok: %s", id)
		}
		return m.ContextWindow
	}
	for id, want := range map[string]int64{"x/disc": 0, "x/manual": 0, "x/reported": 65536, "x/catalog": 32768} {
		if got := ctxOf(c, id); got != want {
			t.Errorf("%s: bağlam %d, beklenen %d", id, got, want)
		}
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("0 bağlam geçerli olmalı: %v", err)
	}
	// Kullanıcı 32768 yazarsa kaydet-yükle sonrası kalır.
	for i := range c.Models {
		if c.Models[i].ID == "x/disc" {
			c.Models[i].ContextWindow = 32768
		}
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	back, _, err := Load(path, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := ctxOf(back, "x/disc"); got != 32768 {
		t.Fatalf("göç bir kez çalışmalı, kullanıcının değeri silindi: %d", got)
	}
}

func TestValidateRejectsNegativeContext(t *testing.T) {
	c := Default()
	c.Models[0] = core.Model{ID: c.Models[0].ID, ProviderID: c.Models[0].ProviderID, UpstreamID: "u",
		ContextWindow: -1, MaxOutput: 1, Capabilities: []string{core.CapText}, Quality: core.TierEconomy}
	if err := c.Validate(); err == nil {
		t.Fatal("negatif bağlam reddedilmeli")
	}
}
