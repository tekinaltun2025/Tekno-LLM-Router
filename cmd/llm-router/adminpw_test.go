package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tekinaltun/llm-router/internal/secure"
	"github.com/tekinaltun/llm-router/internal/store"
)

func openTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "router.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

// Parola üretilmez: ne ortam değişkeni ne de önceki parola varsa yönetici hesabı boş kalır.
func TestEnsureAdminDoesNotGeneratePassword(t *testing.T) {
	t.Setenv("LLM_ROUTER_ADMIN_PASSWORD", "")
	st := openTestStore(t)
	set, err := ensureAdmin(st)
	if err != nil || set {
		t.Fatalf("ensureAdmin = %v, %v; parola belirlenmemiş olmalı", set, err)
	}
	if _, ok, _ := st.AdminHash(); ok {
		t.Fatal("hiçbir parola yazılmamalıydı")
	}
}

func TestEnsureAdminFromEnvAndKeepsExisting(t *testing.T) {
	st := openTestStore(t)
	t.Setenv("LLM_ROUTER_ADMIN_PASSWORD", "kisa")
	if _, err := ensureAdmin(st); err == nil {
		t.Fatal("6 karakterden kısa ortam parolası reddedilmeli")
	}
	t.Setenv("LLM_ROUTER_ADMIN_PASSWORD", "ortamdan-gelen-parola-1")
	set, err := ensureAdmin(st)
	if err != nil || !set {
		t.Fatalf("ortam parolası yazılmalıydı: %v %v", set, err)
	}
	h1, _, _ := st.AdminHash()
	if !secure.VerifyPassword(h1, "ortamdan-gelen-parola-1") {
		t.Fatal("ortam parolası özet olarak saklanmalı")
	}
	// Yükseltme: parola varsa ortam değişkeni onu ezmez.
	t.Setenv("LLM_ROUTER_ADMIN_PASSWORD", "baska-bir-parola-yazma-2")
	if set, err := ensureAdmin(st); err != nil || !set {
		t.Fatalf("var olan parola: %v %v", set, err)
	}
	if h2, _, _ := st.AdminHash(); h2 != h1 {
		t.Fatal("var olan parola değişmemeliydi")
	}
}

// --reset-admin terminal yokken yalnız ortam parolasıyla çalışır; yoksa hata verir ve
// eski parola değişmeden kalır.
func TestResetAdminWithoutTerminal(t *testing.T) {
	st := openTestStore(t)
	old, _ := secure.HashPassword("eski-parola-12345")
	if err := st.SetAdminHash(old); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateAdminSession("sess-hash", "csrf", farFuture()); err != nil {
		t.Fatal(err)
	}
	in := devNull(t) // terminal değil
	var out bytes.Buffer

	t.Setenv("LLM_ROUTER_ADMIN_PASSWORD", "")
	if err := resetAdmin(st, in, &out); err == nil || !strings.Contains(err.Error(), "terminal") {
		t.Fatalf("terminalsiz ve ortamsız sıfırlama hata vermeli: %v", err)
	}
	if h, _, _ := st.AdminHash(); h != old {
		t.Fatal("hata durumunda eski parola değişmemeli")
	}
	if _, ok, _ := st.AdminSession("sess-hash"); !ok {
		t.Fatal("hata durumunda oturumlar korunmalı")
	}

	t.Setenv("LLM_ROUTER_ADMIN_PASSWORD", "kisa")
	if err := resetAdmin(st, in, &out); err == nil {
		t.Fatal("kısa ortam parolası reddedilmeli")
	}
	t.Setenv("LLM_ROUTER_ADMIN_PASSWORD", "yepyeni-parola-12345")
	if err := resetAdmin(st, in, &out); err != nil {
		t.Fatal(err)
	}
	h, _, _ := st.AdminHash()
	if !secure.VerifyPassword(h, "yepyeni-parola-12345") {
		t.Fatal("yeni parola yazılmadı")
	}
	if _, ok, _ := st.AdminSession("sess-hash"); ok {
		t.Fatal("sıfırlama açık oturumları kapatmalı")
	}
}
