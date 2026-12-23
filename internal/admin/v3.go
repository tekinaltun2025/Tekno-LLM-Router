package admin

import (
	"net/http"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
	"github.com/tekinaltun/llm-router/internal/secure"
)

// minAdminPasswordLen, yeni yönetim parolasının en az uzunluğu (karakter).
const minAdminPasswordLen = 6

// POST /admin/api/password — yönetim parolasını değiştirir.
// Gövde: {"current":"...","new":"..."}. Yanlış parola 401, kısa/aynı parola 400.
// Başarıda diğer tüm yönetim oturumları düşer, çağıranınki açık kalır.
// Yanlış parola denemeleri giriş ekranıyla aynı sınırlayıcıdan (admin:<ip>) geçer.
func (s *Server) changePassword(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	ip := remoteIP(r)
	if banned, wait := s.App.Limiter.Banned("admin:" + ip); banned {
		WriteJSON(w, 429, map[string]any{"error": "too many attempts", "retry_after": int(wait.Seconds()) + 1})
		return
	}
	var body struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if err := decodeLimit(r, &body, 64<<10); err != nil || body.Current == "" || body.New == "" {
		WriteJSON(w, 400, map[string]any{"error": "current and new password required"})
		return
	}
	hash, ok, err := s.App.Store.AdminHash()
	if err != nil {
		WriteJSON(w, 500, map[string]any{"error": "admin account is not initialised"})
		return
	}
	if !ok {
		WriteJSON(w, 409, setupRequiredBody)
		return
	}
	if !verifyAdminPassword(hash, body.Current) {
		s.App.Limiter.FailAuth("admin:" + ip)
		s.App.Store.Audit("admin", "password_change_failure", "ip="+ip)
		WriteJSON(w, 401, map[string]any{"error": "wrong password"})
		return
	}
	if len([]rune(body.New)) < minAdminPasswordLen {
		WriteJSON(w, 400, map[string]any{"error": "new password must be at least 6 characters"})
		return
	}
	if body.New == body.Current {
		WriteJSON(w, 400, map[string]any{"error": "new password must differ from the current one"})
		return
	}
	newHash, err := secure.HashPassword(body.New)
	if err != nil {
		WriteJSON(w, 500, map[string]any{"error": "password hash failed"})
		return
	}
	keep := ""
	if c, err := r.Cookie("llmr_admin"); err == nil {
		keep = secure.HashToken(c.Value)
	}
	if err := s.App.Store.SetAdminHashKeepSession(newHash, keep); err != nil {
		WriteJSON(w, 500, map[string]any{"error": "could not store the new password"})
		return
	}
	s.App.Store.Audit("admin", "admin_password_change", "ip="+ip)
	WriteJSON(w, 200, map[string]any{"ok": true})
}

// PUT /admin/api/routing/default-tier — yalnız Routing.DefaultTier'ı değiştirir
// (kurallar, rotalar, izin/yasak listeleri dokunulmaz; kural sürümü kaydedilmez).
func (s *Server) putDefaultTier(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var body struct {
		Tier string `json:"tier"`
	}
	if err := decode(r, &body); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	if core.TierRank(body.Tier) < 0 {
		WriteJSON(w, 400, map[string]any{"error": "tier must be ekonomik, dengeli or en-iyi"})
		return
	}
	if err := s.App.Update(func(c *config.Config) error {
		c.Routing.DefaultTier = body.Tier
		return nil
	}); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	s.App.Store.Audit("admin", "default_tier_update", "tier="+body.Tier)
	WriteJSON(w, 200, map[string]any{"ok": true, "default_tier": body.Tier})
}

// POST /admin/api/sharing/off — paylaşımı kapatır, açık paylaşım bağlantılarını
// keser. Anahtarlara/kişilere dokunmaz; tekrarlanması zararsızdır.
func (s *Server) sharingOff(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	s.App.Share.KillAll()
	if err := s.App.Update(func(c *config.Config) error { c.Sharing.Mode = "off"; return nil }); err != nil {
		s.App.Store.Audit("admin", "sharing_off", "connections cancelled; config not saved: "+err.Error())
		WriteJSON(w, 500, map[string]any{"error": "connections were cancelled but the setting could not be saved: " + err.Error()})
		return
	}
	s.App.Store.Audit("admin", "sharing_off", "")
	WriteJSON(w, 200, map[string]any{"ok": true, "mode": "off"})
}

// POST /admin/api/people/{id}/enabled — kişiyi duraklatır/sürdürür (geri alınabilir).
// Gövde: {"enabled": true|false}. master duraklatılamaz (409); silinmiş kişi 404.
func (s *Server) setPersonEnabled(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	id := r.PathValue("id")
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if err := decode(r, &body); err != nil || body.Enabled == nil {
		WriteJSON(w, 400, map[string]any{"error": "enabled (true|false) required"})
		return
	}
	person, ok, err := s.App.Store.PersonByID(id)
	if err != nil {
		WriteJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	if !ok || person.Deleted {
		WriteJSON(w, 404, map[string]any{"error": "person not found"})
		return
	}
	enabled := *body.Enabled
	if id == masterKeyID && !enabled {
		WriteJSON(w, 409, map[string]any{"error": "the master key cannot be paused; it can only be reset"})
		return
	}
	if err := s.App.Store.DisablePerson(id, !enabled); err != nil {
		WriteJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	out := map[string]any{"ok": true, "enabled": enabled}
	if enabled {
		s.App.Store.Audit("admin", "person_resume", "id="+id)
	} else {
		s.App.Store.Audit("admin", "person_pause", "id="+id)
		if warn := s.shareGuardAfterRemoval(); warn != "" {
			out["warning"] = warn
		}
	}
	WriteJSON(w, 200, out)
}

// shareGuardAfterRemoval (H2): etkin anahtar kalmadıysa yerel ağ paylaşımını
// kapatır. Kaydedilemezse uyarı metni döner.
func (s *Server) shareGuardAfterRemoval() string {
	warn := ""
	if active, _ := s.App.Store.CountPeople(false); active == 0 && s.App.Config().Sharing.Mode != "off" {
		s.App.Share.KillAll()
		if err := s.App.Update(func(c *config.Config) error { c.Sharing.Mode = "off"; return nil }); err != nil {
			warn = "sharing could not be switched off in the saved settings: " + err.Error()
		}
	}
	s.App.Share.SetOpen(s.App.Share.Open())
	return warn
}
