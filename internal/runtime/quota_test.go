package runtime

import (
	"context"
	"net"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/quota"
	"github.com/tekinaltun/llm-router/internal/secure"
	"github.com/tekinaltun/llm-router/internal/state"
	"github.com/tekinaltun/llm-router/internal/store"
)

func stacks() string {
	buf := make([]byte, 1<<20)
	return string(buf[:goruntime.Stack(buf, true)])
}

// Start kota döngüsünü başlatır, Close durdurur. Sağlayıcılar yalnız sahte
// kaynakla ve boş bir HOME ile sorulur; dışarıya istek çıkmaz.
func TestStartRunsQuotaLoopAndCloseStopsIt(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	if quotaLoop {
		t.Fatal("testlerde döngü varsayılan olarak kapalı olmalı")
	}
	quotaLoop = true
	t.Cleanup(func() { quotaLoop = false })

	port := func() int {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		return l.Addr().(*net.TCPAddr).Port
	}
	dir := t.TempDir()
	cfg := config.Default()
	cfg.APIHost, cfg.AdminHost = "127.0.0.1", "127.0.0.1"
	cfg.APIPort, cfg.AdminPort = port(), port()
	cfg.Sharing.Mode = "off"
	cfg.Providers = []config.Provider{{ID: "q", Name: "Q", Kind: "openai", BaseURL: "http://127.0.0.1:2/v1",
		AuthStyle: "none", AllowPrivate: true, Enabled: true}}
	cfg.Models = nil
	cfg.Routing.Rules, cfg.Routing.Routes = nil, nil
	if err := cfg.Save(dir + "/config.json"); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(dir + "/router.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	vault, _, err := secure.LoadVault(dir)
	if err != nil {
		t.Fatal(err)
	}
	app := state.New(cfg, dir+"/config.json", dir, st, vault, "test")
	app.Quota.Register(func(p config.Provider) bool { return p.ID == "q" },
		func(context.Context, config.Provider) quota.Snapshot { return quota.Snapshot{Status: quota.StatusOK} })
	rt := New(app)
	if err := rt.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)

	// İlk sorgu başlangıçtan kısa süre sonra yapılır.
	for deadline := time.Now().Add(15 * time.Second); app.Quota.LastRun().IsZero(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("döngü sorgu yapmadı")
		}
	}
	if _, ok := app.Quota.Snapshot("q"); !ok {
		t.Fatal("sonuç yok")
	}
	if !strings.Contains(stacks(), "quota.(*Manager).Run(") {
		t.Fatal("döngü görünmüyor")
	}
	rt.Close()
	for deadline := time.Now().Add(3 * time.Second); strings.Contains(stacks(), "quota.(*Manager).Run("); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("Close döngüyü durdurmadı")
		}
	}
}
