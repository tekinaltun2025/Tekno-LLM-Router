//go:build !nocli

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// CLI'li sürümlerde sunucu yerel giriş jetonunu (0600) üretir, kapanışta siler.
func TestLocalTokenCreatedWithCLI(t *testing.T) {
	app := testApp(t)
	stop := startLocalToken(app)
	p := filepath.Join(app.DataDir, "cli.token")
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatalf("cli.token yok: %v", err)
	}
	if runtimeIsUnix() && fi.Mode().Perm() != 0o600 {
		t.Errorf("cli.token izni %v, 0600 beklenir", fi.Mode().Perm())
	}
	stop()
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Error("kapanışta cli.token silinmeli")
	}
}
