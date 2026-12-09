package ratelimit

import (
	"testing"
	"time"
)

func TestAcquireResizeAndDoubleRelease(t *testing.T) {
	l := New()
	r1, ok := l.Acquire("k", 1)
	if !ok {
		t.Fatal("ilk Acquire")
	}
	if _, ok := l.Acquire("k", 1); ok {
		t.Fatal("limit aşıldı ama izin verildi")
	}
	// max değişince yeni semafor
	r2, ok := l.Acquire("k", 2)
	if !ok {
		t.Fatal("yeni limitte izin beklenirdi")
	}
	r1()
	r1() // çift çağrı başkasının yuvasını boşaltmamalı
	r2()
	r2()
	a, ok := l.Acquire("k", 2)
	b, ok2 := l.Acquire("k", 2)
	if !ok || !ok2 {
		t.Fatal("iki yuva beklenirdi")
	}
	if _, ok := l.Acquire("k", 2); ok {
		t.Fatal("üçüncü yuva verilmemeliydi")
	}
	a()
	b()
	l.Cleanup()
	if len(l.sems) != 0 {
		t.Fatal("boş semaforlar temizlenmedi")
	}
}

func TestNonceMinTTL(t *testing.T) {
	l := New()
	if !l.AcceptNonce("n", time.Second) {
		t.Fatal("ilk nonce")
	}
	time.Sleep(20 * time.Millisecond)
	if l.AcceptNonce("n", time.Millisecond) {
		t.Fatal("kısa TTL ile tekrar kabul edildi")
	}
}
