package admin

import (
	"net/http"

	"github.com/tekinaltun/llm-router/internal/secure"
	"github.com/tekinaltun/llm-router/internal/store"
)

// storePerson, master gibi sınırsız (kotasız), süresiz uygulama anahtarı kaydı.
func storePerson(id, name, kind, prefix string) store.Person {
	return store.Person{ID: id, Name: name, Kind: kind, KeyPrefix: prefix,
		RateLimitPerMin: 120, MaxConcurrency: 8}
}

// Uygulama anahtarlarının tam metni, göz işaretiyle gösterilebilsin diye
// kasa (Vault) ile şifreli olarak Meta tablosunda saklanır. Doğrulama yine
// yalnız özet (hash) üzerinden yapılır. Bu özellikten ÖNCE üretilmiş
// anahtarların tam metni bilinmez; onlar gösterilemez.
const (
	masterKeyID   = "master"
	masterKeyName = "Master API"
)

func personKeyMeta(id string) string { return "person_key:" + id }

// rememberKey, düz anahtarı kasayla şifreleyip saklar (başarısızlık sessizce yutulur:
// anahtar yine de çalışır, yalnız gösterilemez).
func (s *Server) rememberKey(id, plain string) {
	if s.App.Vault == nil || plain == "" {
		return
	}
	enc, err := s.App.Vault.Encrypt(plain)
	if err != nil {
		return
	}
	_ = s.App.Store.SetMeta(personKeyMeta(id), enc)
}

// storedKey, saklanmış tam anahtarı verir.
func (s *Server) storedKey(id string) (string, bool) {
	if s.App.Vault == nil {
		return "", false
	}
	enc, ok, err := s.App.Store.Meta(personKeyMeta(id))
	if err != nil || !ok || enc == "" {
		return "", false
	}
	plain, err := s.App.Vault.Decrypt(enc)
	if err != nil || plain == "" {
		return "", false
	}
	return plain, true
}

// ensureMaster, master anahtarı yoksa oluşturur; varsa saklı metnini verir.
// rotate true ise yeni anahtar üretir (eskisi geçersiz olur).
func (s *Server) ensureMaster(rotate bool) (key, prefix string, err error) {
	p, exists, err := s.App.Store.PersonByID(masterKeyID)
	if err != nil {
		return "", "", err
	}
	if exists && !rotate && !p.Disabled {
		if k, ok := s.storedKey(masterKeyID); ok {
			return k, p.KeyPrefix, nil
		}
	}
	plain, pfx, err := secure.APIKey()
	if err != nil {
		return "", "", err
	}
	if !exists {
		np := storePerson(masterKeyID, masterKeyName, "app", pfx)
		if err := s.App.Store.CreatePerson(np, hashKey(plain)); err != nil {
			return "", "", err
		}
	} else {
		if p.Disabled || p.Deleted {
			// 2.0.4'te master silinebiliyordu; geçiş onu deleted işaretlemiş olabilir.
			if err := s.App.Store.RestorePerson(masterKeyID); err != nil {
				return "", "", err
			}
		}
		if err := s.App.Store.ResetPersonKey(masterKeyID, hashKey(plain), pfx); err != nil {
			return "", "", err
		}
	}
	s.rememberKey(masterKeyID, plain)
	return plain, pfx, nil
}

// POST /admin/api/master-key — master anahtarı (yoksa oluşturarak) gösterir.
func (s *Server) masterKey(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	key, prefix, err := s.ensureMaster(false)
	if err != nil {
		WriteJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	s.App.Store.Audit("admin", "master_key_view", "")
	WriteJSON(w, 200, map[string]any{"api_key": key, "key_prefix": prefix, "id": masterKeyID})
}

// POST /admin/api/master-key/reset — master anahtarı yeniler (eskisi geçersiz).
func (s *Server) resetMasterKey(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	key, prefix, err := s.ensureMaster(true)
	if err != nil {
		WriteJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	s.App.Store.Audit("admin", "master_key_reset", "")
	WriteJSON(w, 200, map[string]any{"api_key": key, "key_prefix": prefix, "id": masterKeyID})
}

// POST /admin/api/people/{id}/reveal-key — kişi/uygulama anahtarının tam metni.
func (s *Server) revealPersonKey(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	id := r.PathValue("id")
	p, ok, err := s.App.Store.PersonByID(id)
	if err != nil {
		WriteJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	if !ok || p.Deleted {
		WriteJSON(w, 404, map[string]any{"error": "person not found"})
		return
	}
	key, ok := s.storedKey(id)
	if !ok {
		WriteJSON(w, 404, map[string]any{"error": "key_not_stored", "key_prefix": p.KeyPrefix})
		return
	}
	s.App.Store.Audit("admin", "person_key_view", "id="+id)
	WriteJSON(w, 200, map[string]any{"api_key": key, "key_prefix": p.KeyPrefix})
}
