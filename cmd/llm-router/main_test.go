package main

import (
	"path/filepath"
	"runtime"
	"testing"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/secure"
	"github.com/tekinaltun/llm-router/internal/state"
	"github.com/tekinaltun/llm-router/internal/store"
)

func runtimeIsUnix() bool { return runtime.GOOS != "windows" }

// testApp, geçici klasörlerde küçük bir state.App kurar (sunucu başlamaz).
func testApp(t *testing.T) *state.App {
	t.Helper()
	t.Setenv("PATH", t.TempDir()) // OS anahtarlığına dokunulmasın
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	cfg, _, err := config.Load(cfgPath, true)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "router.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	vault, _, err := secure.LoadVault(dir)
	if err != nil {
		t.Fatal(err)
	}
	return state.New(cfg, cfgPath, dir, st, vault, "test")
}
