package secure

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/crypto/argon2"
)

func RandomBytes(n int) ([]byte, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return b, nil
}

func RandomToken(n int) (string, error) {
	b, err := RandomBytes(n)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// APIKey returns a new person key. The prefix is stored for display; only the
// hash is persisted.
func APIKey() (plain, prefix string, err error) {
	t, err := RandomToken(32)
	if err != nil {
		return "", "", err
	}
	plain = "llmr_" + t
	prefix = plain[:12]
	return plain, prefix, nil
}

func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func EqualHash(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func MaskSecret(plain string) string {
	if plain == "" {
		return ""
	}
	if len(plain) <= 8 {
		return "••••"
	}
	return "••••" + plain[len(plain)-4:]
}

// --- admin password ------------------------------------------------------

func HashPassword(password string) (string, error) {
	salt, err := RandomBytes(16)
	if err != nil {
		return "", err
	}
	const mem = 64 * 1024
	const timeCost = 3
	const threads = 2
	key := argon2.IDKey([]byte(password), salt, timeCost, mem, threads, 32)
	return fmt.Sprintf("argon2id$v=19$m=%d,t=%d,p=%d$%s$%s",
		mem, timeCost, threads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

func VerifyPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 5 || parts[0] != "argon2id" {
		return false
	}
	var mem, timeCost uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[2], "m=%d,t=%d,p=%d", &mem, &timeCost, &threads); err != nil {
		return false
	}
	// Bozuk/kötü niyetli parametreler panik ya da aşırı bellek üretmesin.
	if timeCost < 1 || timeCost > 64 || threads < 1 || mem < 8*uint32(threads) || mem > 1<<20 {
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[3])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[4])
	if err1 != nil || err2 != nil || len(want) < 16 || len(salt) < 8 {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, timeCost, mem, threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// GeneratePassword returns a high-entropy, human-copyable one-time password.
func GeneratePassword() (string, error) {
	b, err := RandomBytes(24)
	if err != nil {
		return "", err
	}
	s := base64.RawURLEncoding.EncodeToString(b)
	return s[:6] + "-" + s[6:12] + "-" + s[12:18] + "-" + s[18:30], nil
}

// --- provider secret encryption -----------------------------------------

type Vault struct {
	key []byte
}

func LoadVault(dir string) (*Vault, bool, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, false, err
	}
	chmod(dir, 0o700)
	path := filepath.Join(dir, "master.key")
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		k, err := RandomBytes(32)
		if err != nil {
			return nil, false, err
		}
		// O_EXCL: yarışta başka bir süreç anahtarı yazdıysa ezme, onu oku.
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			b, err = os.ReadFile(path)
			if err != nil {
				return nil, false, err
			}
			if len(b) != 32 {
				return nil, false, errors.New("master.key is corrupt (expected 32 bytes)")
			}
			return &Vault{key: b}, false, nil
		}
		if err != nil {
			return nil, false, err
		}
		_, werr := f.Write(k)
		if werr == nil {
			werr = f.Sync()
		}
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			_ = os.Remove(path)
			return nil, false, werr
		}
		chmod(path, 0o600)
		return &Vault{key: k}, true, nil
	}
	if err != nil {
		return nil, false, err
	}
	if len(b) != 32 {
		return nil, false, errors.New("master.key is corrupt (expected 32 bytes)")
	}
	chmod(path, 0o600)
	return &Vault{key: b}, false, nil
}

func chmod(path string, mode os.FileMode) {
	if runtime.GOOS != "windows" {
		_ = os.Chmod(path, mode)
	}
}

func (v *Vault) Encrypt(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	block, err := aes.NewCipher(v.key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce, err := RandomBytes(gcm.NonceSize())
	if err != nil {
		return "", err
	}
	ct := gcm.Seal(nil, nonce, []byte(plain), nil)
	out := append(nonce, ct...)
	return "v1:" + base64.RawStdEncoding.EncodeToString(out), nil
}

func (v *Vault) Decrypt(enc string) (string, error) {
	if enc == "" {
		return "", nil
	}
	if !strings.HasPrefix(enc, "v1:") {
		return "", errors.New("unknown secret format")
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(enc, "v1:"))
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(v.key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("secret too short")
	}
	nonce, ct := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	pt, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return "", errors.New("secret cannot be decrypted with this master.key")
	}
	return string(pt), nil
}
