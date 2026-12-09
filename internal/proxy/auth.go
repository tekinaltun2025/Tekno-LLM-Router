package proxy

import (
	"context"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/tekinaltun/llm-router/internal/devicesig"
	"github.com/tekinaltun/llm-router/internal/secure"
	"github.com/tekinaltun/llm-router/internal/store"
)

type Principal struct {
	ID       string
	Name     string
	Kind     string
	Owner    bool
	HasKey   bool
	Person   store.Person
	SourceIP string
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func extractKey(r *http.Request) string {
	if a := r.Header.Get("Authorization"); a != "" {
		parts := strings.SplitN(a, " ", 2)
		if len(parts) == 2 && strings.EqualFold(parts[0], "bearer") {
			return strings.TrimSpace(parts[1])
		}
	}
	if k := r.Header.Get("x-api-key"); k != "" {
		return strings.TrimSpace(k)
	}
	if k := r.Header.Get("X-Api-Key"); k != "" {
		return strings.TrimSpace(k)
	}
	if k := r.Header.Get("x-goog-api-key"); k != "" {
		return strings.TrimSpace(k)
	}
	return ""
}

// IdentityHeader, tünel sağlayıcısının güvenilir kimlik başlığının adıdır.
// Bilinmeyen sağlayıcı için boş döner (başlığa güvenilmez).
func IdentityHeader(provider string) string {
	switch provider {
	case "tailscale":
		return "Tailscale-User-Login"
	case "cloudflare":
		return "Cf-Access-Authenticated-User-Email"
	case "custom":
		return "X-Tunnel-Identity"
	}
	return ""
}

// banKey, yasak anahtarını üretir: dinleyici kaynağı her zaman dâhildir;
// kimlik başlığı yalnız internet kaynağında ve yapılandırılmış sağlayıcının
// başlığıysa kullanılır, aksi hâlde IP.
func (p *Proxy) banKey(r *http.Request, ip string) string {
	source := sourceOf(r)
	if source == "internet" {
		if h := IdentityHeader(p.App.Config().Sharing.Tunnel.Provider); h != "" {
			if v := strings.TrimSpace(r.Header.Get(h)); v != "" {
				return source + "|id:" + v
			}
		}
	}
	return source + "|ip:" + ip
}

// authenticate returns a principal or writes the error itself. requireAuth is
// true on every shared listener; loopback may act as the owner without a key.
func (p *Proxy) authenticate(w http.ResponseWriter, r *http.Request, format string, requireAuth bool, body []byte) (*Principal, bool) {
	ip := clientIP(r)
	banKey := p.banKey(r, ip)
	key := extractKey(r)
	if key == "" {
		if requireAuth {
			WriteError(w, format, http.StatusUnauthorized, "missing_key", "this endpoint requires a person key", 0)
			return nil, false
		}
		if !isLoopback(ip) {
			WriteError(w, format, http.StatusUnauthorized, "missing_key", "a person key is required", 0)
			return nil, false
		}
		return &Principal{Owner: true, Name: "owner", Kind: "owner", SourceIP: ip}, true
	}
	person, ok, err := p.App.Store.PersonByKeyHash(secure.HashToken(key))
	if err != nil {
		WriteError(w, format, http.StatusInternalServerError, "auth_error", "authentication store error", 0)
		return nil, false
	}
	if !ok || person.Disabled || (!person.ExpiresAt.IsZero() && person.ExpiresAt.Before(time.Now())) {
		// Yasak yalnız geçersiz anahtar yolunda işler; geçerli anahtar ve
		// anahtarsız sahip isteği hiçbir zaman yasaktan etkilenmez.
		if banned, wait := p.App.Limiter.Banned(banKey); banned {
			WriteError(w, format, http.StatusTooManyRequests, "temporarily_banned", "too many failed attempts; try again later", int(wait.Seconds())+1)
			return nil, false
		}
		banned, wait := p.App.Limiter.FailAuth(banKey)
		p.App.Store.Audit("api", "auth_failure", "src="+banKey+" reason=invalid_key")
		if banned {
			WriteError(w, format, http.StatusTooManyRequests, "temporarily_banned", "too many failed attempts; try again later", int(wait.Seconds())+1)
			return nil, false
		}
		WriteError(w, format, http.StatusUnauthorized, "invalid_key", "invalid or expired person key", 0)
		return nil, false
	}
	if person.RateLimitPerMin > 0 && !p.App.Limiter.Allow("person:"+person.ID, person.RateLimitPerMin) {
		WriteError(w, format, http.StatusTooManyRequests, "rate_limited", "person rate limit exceeded", 60)
		return nil, false
	}
	if person.PublicKey != "" && p.App.Config().Connect.RequireSigned {
		pub := r.Header.Get("X-Device-PublicKey")
		sig := r.Header.Get("X-Device-Signature")
		ts := r.Header.Get("X-Device-Timestamp")
		nonce := r.Header.Get("X-Device-Nonce")
		if pub == "" || sig == "" || ts == "" || nonce == "" {
			WriteError(w, format, http.StatusUnauthorized, "signature_required", "this key is bound to a device and requires a signed request", 0)
			return nil, false
		}
		if !secure.EqualHash(pub, person.PublicKey) {
			WriteError(w, format, http.StatusUnauthorized, "wrong_device", "request was not signed by the paired device", 0)
			return nil, false
		}
		if err := devicesig.Verify(pub, r.Method, r.URL.RequestURI(), body, ts, nonce, sig); err != nil {
			// Yasak yalnız imza hatası yolunda işler; doğru imzalı istek etkilenmez.
			if banned, wait := p.App.Limiter.Banned(banKey); banned {
				WriteError(w, format, http.StatusTooManyRequests, "temporarily_banned", "too many failed attempts; try again later", int(wait.Seconds())+1)
				return nil, false
			}
			p.App.Limiter.FailAuth(banKey)
			p.App.Store.Audit("api", "signature_failure", "person="+person.ID+" src="+banKey)
			WriteError(w, format, http.StatusUnauthorized, "bad_signature", err.Error(), 0)
			return nil, false
		}
		if !p.App.Limiter.AcceptNonce(person.ID+"|"+nonce, 10*time.Minute) {
			WriteError(w, format, http.StatusUnauthorized, "replay", "signed request nonce was already used", 0)
			return nil, false
		}
	}
	p.App.Store.TouchPerson(person.ID)
	return &Principal{ID: person.ID, Name: person.Name, Kind: person.Kind, HasKey: true, Person: person, SourceIP: ip}, true
}

func isLoopback(ip string) bool {
	parsed := net.ParseIP(ip)
	return parsed != nil && parsed.IsLoopback()
}

type sourceKey struct{}

func WithSource(r *http.Request, source string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), sourceKey{}, source))
}

func sourceOf(r *http.Request) string {
	if v, ok := r.Context().Value(sourceKey{}).(string); ok {
		return v
	}
	return "loopback"
}
