// Package devicesig implements the signed-request protocol used by
// llm-router-connect. A stolen person key cannot be used from another machine
// because the paired device's private key never leaves that device.
package devicesig

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strconv"
	"time"
)

const MaxSkew = 5 * time.Minute

func message(method, path string, body []byte, timestamp, nonce string) []byte {
	sum := sha256.Sum256(body)
	return []byte(method + "\n" + path + "\n" + hex.EncodeToString(sum[:]) + "\n" + timestamp + "\n" + nonce)
}

func Sign(priv ed25519.PrivateKey, method, path string, body []byte) (pub, sig, ts, nonce string) {
	ts = strconv.FormatInt(time.Now().Unix(), 10)
	sum, _ := randomNonce()
	nonce = sum
	sig = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, message(method, path, body, ts, nonce)))
	pub = base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey))
	return
}

func randomNonce() (string, error) {
	b := make([]byte, 18)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func Verify(pubB64, method, path string, body []byte, ts, nonce, sigB64 string) error {
	pubRaw, err := base64.StdEncoding.DecodeString(pubB64)
	if err != nil || len(pubRaw) != ed25519.PublicKeySize {
		return errors.New("invalid device public key")
	}
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return errors.New("invalid device timestamp")
	}
	if d := time.Since(time.Unix(sec, 0)); d > MaxSkew || d < -MaxSkew {
		return errors.New("device timestamp outside the allowed window")
	}
	if nonce == "" || len(nonce) > 128 {
		return errors.New("invalid device nonce")
	}
	sig, err := base64.StdEncoding.DecodeString(sigB64)
	if err != nil {
		return errors.New("invalid device signature encoding")
	}
	if !ed25519.Verify(ed25519.PublicKey(pubRaw), message(method, path, body, ts, nonce), sig) {
		return errors.New("device signature mismatch")
	}
	return nil
}

// SPKIHash returns the base64 SHA-256 of a certificate's SubjectPublicKeyInfo,
// suitable for pinning.
func SPKIHash(der []byte) (string, error) {
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	return base64.StdEncoding.EncodeToString(sum[:]), nil
}

func KeyID(pubB64 string) string {
	sum := sha256.Sum256([]byte(pubB64))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
