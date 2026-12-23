package config

import (
	"bytes"
	"log"
	"os"
	"strings"
	"testing"
)

func TestDanglingRouteReferences(t *testing.T) {
	for _, edit := range []func(*Config){
		func(c *Config) { c.Routing.ExplicitFallbackRoute = "yok" },
		func(c *Config) { c.Routing.BackgroundRoute = "yok" },
	} {
		c := Default()
		edit(c)
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), `"yok" adlı yönlendirme yok`) {
			t.Fatalf("kopuk başvuru kabul edildi: %v", err)
		}
	}

	// Diskteki kopuk başvuru açılışı engellemez; sağlam olan korunur.
	path := t.TempDir() + "/config.json"
	c := Default()
	c.Routing.Routes = []CustomRoute{{Name: "var"}}
	c.Routing.ExplicitFallbackRoute, c.Routing.BackgroundRoute = "yok", "var"
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	log.SetOutput(&logs)
	defer log.SetOutput(os.Stderr)
	got, _, err := Load(path, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := got.Validate(); err != nil {
		t.Fatalf("açılış engellendi: %v", err)
	}
	if got.Routing.ExplicitFallbackRoute != "" || got.Routing.BackgroundRoute != "var" {
		t.Fatalf("yönlendirme %+v", got.Routing)
	}
	if strings.Count(logs.String(), "\n") != 1 || !strings.Contains(logs.String(), "explicit_fallback_route=yok") {
		t.Fatalf("uyarı %q", logs.String())
	}
}

func TestValidSessionHeader(t *testing.T) {
	for _, s := range []string{"", "CommandCode-Session-Id", "X-QA-Conv", "X-Session-Id", "x-conversation-id", strings.Repeat("x", 64)} {
		if !validSessionHeader(s) {
			t.Errorf("%q reddedildi", s)
		}
	}
	for _, s := range []string{"Authorization", "Proxy-Authorization", "proxy-connection", "Cookie", "Set-Cookie", "HOST",
		"Content-Length", "Content-Type", "Transfer-Encoding", "Connection", "Upgrade", "TE", "trailer", "User-Agent",
		"Accept", "Accept-Encoding", "x-goog-api-key", "X-ApiKey", "X-Auth-Id", "X-Token", "Client-Secret",
		"X Bad", "X:Bad", "X-ş", strings.Repeat("x", 65), strings.Repeat("x", 5000)} {
		if validSessionHeader(s) {
			t.Errorf("%.40q kabul edildi", s)
		}
	}
}
