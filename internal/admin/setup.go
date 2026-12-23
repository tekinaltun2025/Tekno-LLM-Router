package admin

import (
	"net/http"

	"github.com/tekinaltun/llm-router/internal/secure"
)

// setupRequiredBody, yönetim parolası henüz belirlenmemişken parola isteyen
// uçların 409 yanıtıdır.
var setupRequiredBody = map[string]any{"error": "setup required", "setup_required": true}

// GET /admin/api/setup — oturumsuz: yönetim parolası henüz belirlenmemiş mi?
// Yönetim dinleyicisi yalnız bu makineden erişilir (kapı: loopback + Host + Origin).
func (s *Server) setupStatus(w http.ResponseWriter, r *http.Request) {
	_, ok, err := s.App.Store.AdminHash()
	if err != nil {
		WriteJSON(w, 500, map[string]any{"error": "could not read the admin account"})
		return
	}
	WriteJSON(w, 200, map[string]any{"required": !ok})
}

// POST /admin/api/setup — ilk kurulum: yönetim parolasını belirler ve oturum açar.
// Gövde: {"password":"..."}. Parola zaten varsa 409, 6 karakterden kısaysa 400.
// Parola yalnız hiç belirlenmemişken kabul edilir; sonradan değiştirmek için
// POST /admin/api/password kullanılır.
func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Password string `json:"password"`
	}
	if err := decodeLimit(r, &body, 64<<10); err != nil || body.Password == "" {
		WriteJSON(w, 400, map[string]any{"error": "password required"})
		return
	}
	_, ok, err := s.App.Store.AdminHash()
	if err != nil {
		WriteJSON(w, 500, map[string]any{"error": "could not read the admin account"})
		return
	}
	if ok {
		WriteJSON(w, 409, map[string]any{"error": "admin password is already set"})
		return
	}
	if len([]rune(body.Password)) < minAdminPasswordLen {
		WriteJSON(w, 400, map[string]any{"error": "password must be at least 6 characters"})
		return
	}
	hash, err := secure.HashPassword(body.Password)
	if err != nil {
		WriteJSON(w, 500, map[string]any{"error": "password hash failed"})
		return
	}
	created, err := s.App.Store.SetAdminHashIfEmpty(hash)
	if err != nil {
		WriteJSON(w, 500, map[string]any{"error": "could not store the password"})
		return
	}
	if !created { // başka bir istek önce davrandı
		WriteJSON(w, 409, map[string]any{"error": "admin password is already set"})
		return
	}
	s.App.Store.Audit("system", "admin_initialised", "setup ip="+remoteIP(r))
	s.startSession(w, r, "login_success", "setup")
}
