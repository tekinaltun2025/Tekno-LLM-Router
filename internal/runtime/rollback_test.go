package runtime

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/tekinaltun/llm-router/internal/guard"
)

// Yeni portlar açılamadığında (ör. yedek farklı portlarla içe aktarıldı ve o
// portlar dolu) yönetim ekranı ölü kalmamalı; eski dinleyicilere dönülmeli.
// Bu senaryo aksi hâlde tarayıcıda "Failed to fetch" olarak görünür.
func TestApplyRollsBackWhenAdminPortBusy(t *testing.T) {
	// Yönetim portunu başka bir süreç işgal etsin.
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	busyPort := busy.Addr().(*net.TCPAddr).Port

	g, err := guard.NewGate([]string{"127.0.0.1"}, nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) })

	rt := &Runtime{running: map[string]*running{}}
	t.Cleanup(rt.Close)

	// Çalışan bir yönetim dinleyicisi kur.
	if err := rt.startLocked(listenerSpec{name: "admin", addr: "127.0.0.1:0", gate: g, handler: ok}); err != nil {
		t.Fatal(err)
	}
	if rt.running["admin"] == nil {
		t.Fatal("admin listener did not start")
	}

	// İşgal edilmiş porta geçmeyi dene: hata dönmeli.
	busySpec := listenerSpec{name: "admin", addr: fmt.Sprintf("127.0.0.1:%d", busyPort), gate: g, handler: ok}
	if err := rt.applySpecs([]listenerSpec{busySpec}); err == nil {
		t.Fatal("expected apply to fail on a busy port")
	}

	// Eski dinleyici geri gelmiş olmalı, aksi hâlde yönetim ekranı erişilemez.
	if rt.running["admin"] == nil {
		t.Fatal("admin listener was not restored; the admin screen would be unreachable")
	}
	req := httptest.NewRequest("GET", "/", nil)
	req.Host = "127.0.0.1"
	rec := httptest.NewRecorder()
	rt.running["admin"].srv.Handler.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("restored admin listener status = %d", rec.Code)
	}
}

func TestFingerprintIncludesCIDRsAndRequireLocal(t *testing.T) {
	rt := &Runtime{}
	mk := func(cidr string, local bool) string {
		g, _ := guard.NewGate([]string{"h"}, nil, []string{cidr}, local)
		return rt.fingerprint(listenerSpec{name: "x", addr: "a", gate: g})
	}
	if mk("10.0.0.0/8", false) == mk("192.168.0.0/16", false) {
		t.Fatal("CIDR içeriği parmak izine girmiyor")
	}
	if mk("10.0.0.0/8", false) == mk("10.0.0.0/8", true) {
		t.Fatal("RequireLocal parmak izine girmiyor")
	}
}
