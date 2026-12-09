package secure

import (
	"os"
	"path/filepath"
	"testing"
)

func TestVerifyPasswordHardening(t *testing.T) {
	h, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !VerifyPassword(h, "correct horse battery") || VerifyPassword(h, "wrong") {
		t.Fatal("temel doğrulama bozuk")
	}
	for _, bad := range []string{
		"", "argon2id$v=19$m=65536,t=0,p=2$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAA",
		"argon2id$v=19$m=65536,t=3,p=0$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAA",
		"argon2id$v=19$m=4294967295,t=3,p=2$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAA",
		"argon2id$v=19$m=65536,t=3,p=2$AAAAAAAAAAAAAAAAAAAAAA$",
		"argon2id$v=19$m=65536,t=3,p=2$AAAAAAAAAAAAAAAAAAAAAA$AAAA",
	} {
		if VerifyPassword(bad, "") || VerifyPassword(bad, "x") {
			t.Fatalf("kabul edildi: %q", bad)
		}
	}
}

func TestLoadVaultCreateAndReload(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "d")
	v1, created, err := LoadVault(dir)
	if err != nil || !created {
		t.Fatal(err, created)
	}
	enc, _ := v1.Encrypt("sır")
	v2, created, err := LoadVault(dir)
	if err != nil || created {
		t.Fatal(err, created)
	}
	if got, err := v2.Decrypt(enc); err != nil || got != "sır" {
		t.Fatal(got, err)
	}
	if st, _ := os.Stat(dir); st.Mode().Perm() != 0o700 {
		t.Fatalf("dizin izni %v", st.Mode().Perm())
	}
}
