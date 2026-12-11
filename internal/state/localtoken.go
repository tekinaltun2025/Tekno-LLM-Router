package state

import (
	"crypto/subtle"
	"os"
	"path/filepath"

	"github.com/tekinaltun/llm-router/internal/secure"
)

// LocalTokenFile, yerel CLI için parolasız giriş jetonunun veri klasöründeki adı.
const LocalTokenFile = "cli.token"

// localTok, yerel giriş jetonunun yalnız özetini tutar (düz metin yalnız dosyada).
type localTok struct {
	hash string
	path string
}

// InitLocalToken, rastgele bir yerel giriş jetonu üretir, <DataDir>/cli.token
// dosyasına (0600, atomik) yazar ve bellekte yalnız özetini saklar.
// Sunucu her başlayışta jetonu yeniler; eski dosya ezilir.
func (a *App) InitLocalToken() error {
	tok, err := secure.RandomToken(32)
	if err != nil {
		return err
	}
	path := filepath.Join(a.DataDir, LocalTokenFile)
	tmp, err := os.CreateTemp(a.DataDir, LocalTokenFile+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	fail := func(e error) error {
		tmp.Close()
		os.Remove(tmpName)
		return e
	}
	if err := tmp.Chmod(0o600); err != nil {
		return fail(err)
	}
	if _, err := tmp.WriteString(tok + "\n"); err != nil {
		return fail(err)
	}
	if err := tmp.Sync(); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return err
	}
	a.localMu.Lock()
	a.local = &localTok{hash: secure.HashToken(tok), path: path}
	a.localMu.Unlock()
	return nil
}

// CheckLocalToken, verilen jetonun geçerli yerel jeton olup olmadığını sabit
// zamanlı karşılaştırır. Başlatılmamışsa ya da jeton boşsa false döner.
func (a *App) CheckLocalToken(tok string) bool {
	if tok == "" {
		return false
	}
	a.localMu.Lock()
	l := a.local
	a.localMu.Unlock()
	if l == nil {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(secure.HashToken(tok)), []byte(l.hash)) == 1
}

// RemoveLocalToken, jeton dosyasını siler ve jetonu geçersiz kılar (en iyi çaba).
func (a *App) RemoveLocalToken() {
	a.localMu.Lock()
	l := a.local
	a.local = nil
	a.localMu.Unlock()
	if l != nil {
		_ = os.Remove(l.path)
	}
}
