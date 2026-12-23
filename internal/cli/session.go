package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	tokenFileName   = "cli.token"        // sunucunun yazdığı yerel giriş jetonu
	sessionFileName = "cli-session.json" // CLI'nin oturum önbelleği
	passwordEnv     = "LLM_ROUTER_ADMIN_PASSWORD"
)

// LoginError, hiçbir yolla oturum açılamadığını bildirir (çıkış kodu 4).
type LoginError struct{ Msg string }

func (e *LoginError) Error() string { return e.Msg }

// cachedSession, oturum önbelleğindeki bir kayıttır.
type cachedSession struct {
	Cookie    string    `json:"cookie"`
	CSRF      string    `json:"csrf"`
	ExpiresAt time.Time `json:"expires_at"`
}

// SessionCache, <veri klasörü>/cli-session.json dosyasıdır: taban adres →
// oturum haritası. Dosya 0600'dür; yazma atomiktir (geçici dosya + yeniden adlandırma).
type SessionCache struct {
	Path string
	Now  func() time.Time
}

func (s *SessionCache) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *SessionCache) read() map[string]cachedSession {
	m := map[string]cachedSession{}
	if b, err := os.ReadFile(s.Path); err == nil {
		_ = json.Unmarshal(b, &m) // bozuk dosya = boş önbellek
	}
	return m
}

func (s *SessionCache) write(m map[string]cachedSession) error {
	if len(m) == 0 {
		if err := os.Remove(s.Path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.Path, b, 0o600)
}

// Load, süresi dolmamış kaydı verir.
func (s *SessionCache) Load(base string) (cachedSession, bool) {
	c, ok := s.read()[base]
	if !ok || c.Cookie == "" || !c.ExpiresAt.After(s.now().Add(30*time.Second)) {
		return cachedSession{}, false
	}
	return c, true
}

func (s *SessionCache) Save(base string, c cachedSession) error {
	m := s.read()
	m[base] = c
	// süresi dolmuş başka kayıtları da temizle
	for k, v := range m {
		if !v.ExpiresAt.After(s.now()) {
			delete(m, k)
		}
	}
	return s.write(m)
}

func (s *SessionCache) Delete(base string) error {
	m := s.read()
	if _, ok := m[base]; !ok {
		return nil
	}
	delete(m, base)
	return s.write(m)
}

// writeFileAtomic, dosyayı geçici dosya + yeniden adlandırma ile yazar.
func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	fail := func(e error) error {
		tmp.Close()
		os.Remove(name)
		return e
	}
	if err := tmp.Chmod(mode); err != nil {
		return fail(err)
	}
	if _, err := tmp.Write(data); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

// Authenticator, giriş sırasını yürütür: önbellekteki oturum → jeton dosyası →
// LLM_ROUTER_ADMIN_PASSWORD → etkileşimli parola istemi → hata (çıkış kodu 4).
type Authenticator struct {
	BaseURL string
	DataDir string
	// UseTokenFile false ise (örn. --url ile uzak adres) jeton dosyası denenmez.
	UseTokenFile bool
	Getenv       func(string) string
	// PromptPassword nil ise (terminal yok) parola istenmez.
	PromptPassword func() (string, error)
	Cache          *SessionCache
	// Method, son başarılı girişin yolunu söyler: cache|token|env|prompt (bilgi amaçlı).
	Method string
	// Warn, kullanıcıya gösterilecek ikincil bilgi (örn. eski sunucu) için; nil olabilir.
	Warn func(msg string)
}

func (a *Authenticator) getenv(k string) string {
	if a.Getenv != nil {
		return a.Getenv(k)
	}
	return os.Getenv(k)
}

// Login, c için oturum kurar. fresh true ise önbellek atlanır ve silinir (401 sonrası).
func (a *Authenticator) Login(ctx context.Context, c *Client, fresh bool) error {
	if a.Cache != nil {
		if fresh {
			_ = a.Cache.Delete(a.BaseURL)
		} else if cs, ok := a.Cache.Load(a.BaseURL); ok {
			c.SetSession(cs.Cookie, cs.CSRF)
			a.Method = "cache"
			return nil
		}
	}
	res, err := a.freshLogin(ctx, c)
	if err != nil {
		return err
	}
	c.SetSession(res.Cookie, res.CSRF)
	if a.Cache != nil {
		if err := a.Cache.Save(a.BaseURL, cachedSession{Cookie: res.Cookie, CSRF: res.CSRF, ExpiresAt: res.ExpiresAt}); err != nil && a.Warn != nil {
			a.Warn("session cache: " + err.Error())
		}
	}
	return nil
}

func (a *Authenticator) freshLogin(ctx context.Context, c *Client) (LoginResult, error) {
	// Sunucu hiç yanıt vermiyorsa kimlik bilgisi aramanın/istemenin anlamı yok:
	// önce ulaşılabilirliği yoklayıp bağlantı hatasını (çıkış kodu 3) öne alır.
	if err := c.ping(ctx); err != nil {
		return LoginResult{}, err
	}
	// 1) yerel jeton dosyası (sunucu başlarken yazar; parola gerekmez)
	if a.UseTokenFile && a.DataDir != "" {
		if b, err := os.ReadFile(filepath.Join(a.DataDir, tokenFileName)); err == nil {
			if tok := strings.TrimSpace(string(b)); tok != "" {
				res, err := c.LoginToken(ctx, tok)
				if err == nil {
					a.Method = "token"
					return res, nil
				}
				var ae *APIError
				if !errors.As(err, &ae) {
					return LoginResult{}, err // bağlantı sorunu: diğer yollar da boşuna
				}
				// 400/401/…: eski sunucu ya da eskimiş jeton → parolaya düş.
			}
		}
	}
	// Parola henüz belirlenmemişse (taze kurulum) girişin anlamı yok: parola sormak yerine
	// girişsiz çalışan `llm-router password` komutunu göster.
	if req, err := c.SetupRequired(ctx); err == nil && req {
		return LoginResult{}, &LoginError{Msg: "the admin password is not set yet — run `llm-router password` to set it (it needs no login)"}
	}
	// 2) ortam değişkeni
	if pw := a.getenv(passwordEnv); pw != "" {
		a.Method = "env"
		return a.withPassword(ctx, c, pw, "$"+passwordEnv)
	}
	// 3) terminalde parola istemi
	if a.PromptPassword != nil {
		pw, err := a.PromptPassword()
		if err != nil {
			return LoginResult{}, &LoginError{Msg: "password prompt failed: " + err.Error()}
		}
		if pw == "" {
			return LoginResult{}, &LoginError{Msg: "empty password"}
		}
		a.Method = "prompt"
		return a.withPassword(ctx, c, pw, "")
	}
	return LoginResult{}, &LoginError{Msg: "no credentials: start the router on this machine (token file), set " +
		passwordEnv + ", or run in a terminal to type the password"}
}

func (a *Authenticator) withPassword(ctx context.Context, c *Client, pw, source string) (LoginResult, error) {
	res, err := c.LoginPassword(ctx, pw)
	if err == nil {
		return res, nil
	}
	var ae *APIError
	if errors.As(err, &ae) {
		msg := "login failed: " + ae.Message
		if ae.Status == 409 {
			msg = "login failed: the admin password is not set yet — set it in the router's browser screen or run `llm-router password` on the router's machine"
		}
		if source != "" {
			msg += " (" + source + ")"
		}
		if ae.Status == 429 {
			msg += fmt.Sprintf(" — retry in %d s", int(Num(ae.Data["retry_after"])))
		}
		return LoginResult{}, &LoginError{Msg: msg}
	}
	return LoginResult{}, err
}
