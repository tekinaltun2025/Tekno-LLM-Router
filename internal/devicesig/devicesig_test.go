package devicesig

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"
)

func TestSignVerifyAndTamper(t *testing.T) {
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	body := []byte(`{"model":"auto"}`)
	pub, sig, ts, nonce := Sign(priv, "POST", "/v1/chat/completions", body)
	if err := Verify(pub, "POST", "/v1/chat/completions", body, ts, nonce, sig); err != nil {
		t.Fatal(err)
	}
	if err := Verify(pub, "POST", "/v1/chat/completions", []byte(`{"model":"other"}`), ts, nonce, sig); err == nil {
		t.Fatal("tampered body accepted")
	}
	if err := Verify(pub, "GET", "/v1/chat/completions", body, ts, nonce, sig); err == nil {
		t.Fatal("tampered method accepted")
	}
}
