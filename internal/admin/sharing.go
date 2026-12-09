package admin

import (
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/devicesig"
	"github.com/tekinaltun/llm-router/internal/secure"
	"github.com/tekinaltun/llm-router/internal/store"
)

func (s *Server) getSharing(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	cfg := s.App.Config()
	active, _ := s.App.Store.CountPeople(false)
	var ifaces []map[string]any
	ifs, _ := net.Interfaces()
	for _, in := range ifs {
		if in.Flags&net.FlagUp == 0 || in.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := in.Addrs()
		var ips []string
		for _, a := range addrs {
			if ipnet, ok := a.(*net.IPNet); ok && ipnet.IP.To4() != nil {
				ips = append(ips, ipnet.String())
			}
		}
		if len(ips) > 0 {
			ifaces = append(ifaces, map[string]any{"name": in.Name, "addresses": ips})
		}
	}
	WriteJSON(w, 200, map[string]any{"sharing": cfg.Sharing, "open": s.App.Share.Open(),
		"active_people": active, "interfaces": ifaces, "api_port": cfg.APIPort})
}

func (s *Server) putSharing(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var sh config.Sharing
	if err := decode(r, &sh); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	active, _ := s.App.Store.CountPeople(false)
	if err := checkSharing(sh, active); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	err := s.App.Update(func(c *config.Config) error {
		c.Sharing = sh
		return nil
	})
	if err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	if sh.Mode == "off" {
		s.App.Share.KillAll()
	} else {
		s.App.Share.SetOpen(true)
	}
	s.App.Store.Audit("admin", "sharing_update", "mode="+sh.Mode)
	WriteJSON(w, 200, map[string]any{"ok": true, "mode": sh.Mode})
}

func (s *Server) killSharing(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	s.App.Share.KillAll() // bağlantılar her durumda kesilir
	if err := s.App.Update(func(c *config.Config) error { c.Sharing.Mode = "off"; return nil }); err != nil {
		s.App.Store.Audit("admin", "sharing_kill", "connections cancelled; config not saved: "+err.Error())
		WriteJSON(w, 500, map[string]any{"error": "connections were cancelled but the setting could not be saved: " + err.Error()})
		return
	}
	s.App.Store.Audit("admin", "sharing_kill", "all connections cancelled")
	WriteJSON(w, 200, map[string]any{"ok": true, "mode": "off"})
}

// --- people --------------------------------------------------------------

func (s *Server) getPeople(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	people, err := s.App.Store.ListPeople()
	if err != nil {
		WriteJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	type pv struct {
		store.Person
		Usage interface{} `json:"usage"`
		// KeyStored: tam anahtar /reveal-key ile gösterilebilir mi.
		KeyStored bool `json:"key_stored"`
	}
	var out []pv
	for _, p := range people {
		_, stored := s.storedKey(p.ID)
		out = append(out, pv{Person: p, Usage: s.App.Limits.PersonUsage(p.ID), KeyStored: stored})
	}
	WriteJSON(w, 200, map[string]any{"people": out})
}

type personReq struct {
	Name            string   `json:"name"`
	Kind            string   `json:"kind"`
	AllowedModels   []string `json:"allowed_models"`
	DailyRequests   int64    `json:"daily_requests"`
	MonthlyRequests int64    `json:"monthly_requests"`
	DailyTokens     int64    `json:"daily_tokens"`
	MonthlyTokens   int64    `json:"monthly_tokens"`
	ResetInterval   string   `json:"reset_interval"`
	ExpiresInDays   int      `json:"expires_in_days"`
	RateLimitPerMin int      `json:"rate_limit_per_min"`
	MaxConcurrency  int      `json:"max_concurrency"`
}

func validatePersonReq(req personReq) error {
	if strings.TrimSpace(req.Name) == "" {
		return fmt.Errorf("name is required")
	}
	if req.Kind != "" && req.Kind != "person" && req.Kind != "app" {
		return fmt.Errorf("kind must be person or app")
	}
	if req.DailyRequests < 0 || req.MonthlyRequests < 0 || req.DailyTokens < 0 || req.MonthlyTokens < 0 || req.RateLimitPerMin < 0 || req.MaxConcurrency < 0 {
		return fmt.Errorf("limits must not be negative")
	}
	if req.ExpiresInDays < 0 || req.ExpiresInDays > 3650 {
		return fmt.Errorf("expiry out of range")
	}
	return nil
}

func (s *Server) postPerson(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var req personReq
	if err := decode(r, &req); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	if err := validatePersonReq(req); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	p, key, err := s.createPerson(req)
	if err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	s.App.Store.Audit("admin", "person_create", "id="+p.ID+" name="+p.Name)
	WriteJSON(w, 200, map[string]any{"person": p, "api_key": key,
		"note": "This key is shown once. Store it now."})
}

func (s *Server) createPerson(req personReq) (store.Person, string, error) {
	plain, prefix, err := secure.APIKey()
	if err != nil {
		return store.Person{}, "", err
	}
	kind := req.Kind
	if kind == "" {
		kind = "person"
	}
	p := store.Person{ID: newID("p_"), Name: req.Name, Kind: kind, KeyPrefix: prefix,
		AllowedModels: req.AllowedModels, DailyRequests: req.DailyRequests, MonthlyRequests: req.MonthlyRequests,
		DailyTokens: req.DailyTokens, MonthlyTokens: req.MonthlyTokens,
		ResetInterval: req.ResetInterval, RateLimitPerMin: req.RateLimitPerMin,
		MaxConcurrency: req.MaxConcurrency}
	if req.ExpiresInDays > 0 {
		p.ExpiresAt = time.Now().AddDate(0, 0, req.ExpiresInDays)
	}
	if err := s.App.Store.CreatePerson(p, hashKey(plain)); err != nil {
		return store.Person{}, "", err
	}
	s.rememberKey(p.ID, plain)
	return p, plain, nil
}

// personPatch: putPerson gövdesi. Gövdede olmayan (nil) alanlar mevcut değerde kalır.
type personPatch struct {
	Name            *string   `json:"name"`
	Kind            *string   `json:"kind"`
	AllowedModels   *[]string `json:"allowed_models"`
	DailyRequests   *int64    `json:"daily_requests"`
	MonthlyRequests *int64    `json:"monthly_requests"`
	DailyTokens     *int64    `json:"daily_tokens"`
	MonthlyTokens   *int64    `json:"monthly_tokens"`
	ResetInterval   *string   `json:"reset_interval"`
	ExpiresInDays   *int      `json:"expires_in_days"`
	RateLimitPerMin *int      `json:"rate_limit_per_min"`
	MaxConcurrency  *int      `json:"max_concurrency"`
}

func (s *Server) putPerson(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	id := r.PathValue("id")
	old, ok, err := s.App.Store.PersonByID(id)
	if err != nil {
		WriteJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	if !ok || old.Deleted {
		WriteJSON(w, 404, map[string]any{"error": "person not found"})
		return
	}
	var req personPatch
	if err := decode(r, &req); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		old.Name = *req.Name
	}
	if req.Kind != nil && *req.Kind != "" {
		old.Kind = *req.Kind
	}
	if req.AllowedModels != nil {
		old.AllowedModels = *req.AllowedModels
	}
	if req.DailyRequests != nil {
		old.DailyRequests = *req.DailyRequests
	}
	if req.MonthlyRequests != nil {
		old.MonthlyRequests = *req.MonthlyRequests
	}
	if req.DailyTokens != nil {
		old.DailyTokens = *req.DailyTokens
	}
	if req.MonthlyTokens != nil {
		old.MonthlyTokens = *req.MonthlyTokens
	}
	if req.ResetInterval != nil {
		old.ResetInterval = *req.ResetInterval
	}
	if req.RateLimitPerMin != nil {
		old.RateLimitPerMin = *req.RateLimitPerMin
	}
	if req.MaxConcurrency != nil {
		old.MaxConcurrency = *req.MaxConcurrency
	}
	days := 0
	if req.ExpiresInDays != nil {
		days = *req.ExpiresInDays
	}
	if err := validatePersonReq(personReq{Name: old.Name, Kind: old.Kind,
		DailyRequests: old.DailyRequests, MonthlyRequests: old.MonthlyRequests,
		DailyTokens: old.DailyTokens, MonthlyTokens: old.MonthlyTokens,
		RateLimitPerMin: old.RateLimitPerMin, MaxConcurrency: old.MaxConcurrency, ExpiresInDays: days}); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	if req.ExpiresInDays != nil { // yalnız açıkça gönderilirse süre değişir (0 = süresiz)
		if days > 0 {
			old.ExpiresAt = time.Now().AddDate(0, 0, days)
		} else {
			old.ExpiresAt = time.Time{}
		}
	}
	if err := s.App.Store.UpdatePersonProfile(old); err != nil {
		WriteJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	s.App.Store.Audit("admin", "person_update", "id="+id)
	WriteJSON(w, 200, map[string]any{"ok": true})
}

// DELETE /admin/api/people/{id} — kişiyi siler: deleted=1 (+disabled=1) işaretlenir
// ve saklı tam anahtar kaldırılır. Geri alınamaz (duraklatma için /enabled).
// master silinemez (yalnız sıfırlanabilir).
func (s *Server) deletePerson(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	id := r.PathValue("id")
	person, ok, err := s.App.Store.PersonByID(id)
	if err != nil {
		WriteJSON(w, 500, map[string]any{"error": err.Error()})
		return
	} else if !ok || person.Deleted {
		WriteJSON(w, 404, map[string]any{"error": "person not found"})
		return
	}
	if id == masterKeyID {
		WriteJSON(w, 409, map[string]any{"error": "the master key cannot be deleted; it can only be reset"})
		return
	}
	if err := s.App.Store.MarkPersonDeleted(id); err != nil {
		WriteJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	_ = s.App.Store.DeleteMeta(personKeyMeta(id))
	s.App.Store.Audit("admin", "person_delete", "id="+id)
	// H2: son aktif anahtar da silindiyse yerel ağ paylaşımını kapat.
	out := map[string]any{"ok": true}
	if warn := s.shareGuardAfterRemoval(); warn != "" {
		out["warning"] = warn
	}
	WriteJSON(w, 200, out)
}

func (s *Server) resetPersonKey(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	id := r.PathValue("id")
	person, ok, err := s.App.Store.PersonByID(id)
	if err != nil {
		WriteJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	if !ok {
		WriteJSON(w, 404, map[string]any{"error": "person not found"})
		return
	}
	if person.Deleted {
		WriteJSON(w, 409, map[string]any{"error": "person is deleted; a deleted person's key cannot be reset"})
		return
	}
	if person.Disabled {
		WriteJSON(w, 409, map[string]any{"error": "person is paused; resume it before resetting its key"})
		return
	}
	plain, prefix, err := secure.APIKey()
	if err != nil {
		WriteJSON(w, 500, map[string]any{"error": "entropy error"})
		return
	}
	if err := s.App.Store.ResetPersonKey(id, hashKey(plain), prefix); err != nil {
		WriteJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	s.rememberKey(id, plain)
	s.App.Store.Audit("admin", "person_key_reset", "id="+id)
	WriteJSON(w, 200, map[string]any{"api_key": plain, "note": "shown once"})
}

// --- invites and pairing -------------------------------------------------

func (s *Server) getPairings(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	pair, _ := s.App.Store.ListPairings()
	WriteJSON(w, 200, map[string]any{"pairings": pair})
}

func (s *Server) getInvites(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	inv, _ := s.App.Store.ListInvites()
	pair, _ := s.App.Store.ListPairings()
	WriteJSON(w, 200, map[string]any{"invites": inv, "pairings": pair})
}

func (s *Server) postInvite(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var body struct {
		PersonID   string `json:"person_id"`
		Name       string `json:"name"`
		TTLMinutes int    `json:"ttl_minutes"`
	}
	if err := decode(r, &body); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	if body.TTLMinutes <= 0 {
		body.TTLMinutes = 15
	}
	if body.TTLMinutes > 1440 {
		body.TTLMinutes = 1440
	}
	if body.PersonID != "" {
		if pp, ok, _ := s.App.Store.PersonByID(body.PersonID); !ok || pp.Deleted {
			WriteJSON(w, 400, map[string]any{"error": "person not found"})
			return
		}
	}
	code, err := secure.RandomToken(24)
	if err != nil {
		WriteJSON(w, 500, map[string]any{"error": "entropy error"})
		return
	}
	expires := time.Now().Add(time.Duration(body.TTLMinutes) * time.Minute)
	if err := s.App.Store.CreateInvite(hashKey(code), body.PersonID, body.Name, expires); err != nil {
		WriteJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	cfg := s.App.Config()
	pin := certPin(cfg.Sharing.TLSCertFile)
	server := cfg.APIBaseURL()
	if len(cfg.Sharing.PublicHosts) > 0 {
		scheme := "http"
		if cfg.Sharing.TLSEnabled {
			scheme = "https"
		}
		server = scheme + "://" + cfg.Sharing.PublicHosts[0] + "/v1"
	}
	s.App.Store.Audit("admin", "invite_create", "person="+body.PersonID)
	WriteJSON(w, 200, map[string]any{
		"invite": code, "expires_at": expires,
		"link":            "llmrouter://pair?server=" + server + "&invite=" + code + pinQuery(pin),
		"command":         "llm-router-connect pair --server " + server + " --invite " + code + pinFlag(pin),
		"pin_spki_sha256": pin,
		"note":            "single-use, short-lived, carries no API key",
	})
}

func (s *Server) approvePairing(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	id := r.PathValue("id")
	pr, _, ok, err := s.App.Store.PairingByID(id)
	if err != nil || !ok {
		WriteJSON(w, 404, map[string]any{"error": "pairing not found"})
		return
	}
	if pr.Status != "pending" || time.Now().After(pr.ExpiresAt) {
		WriteJSON(w, 400, map[string]any{"error": "pairing is not pending or has expired"})
		return
	}
	personID := pr.PersonID
	created := false
	if personID == "" {
		p, _, err := s.createPerson(personReq{Name: "device " + firstNonEmpty(pr.DeviceName, pr.ID), RateLimitPerMin: 60, MaxConcurrency: 4})
		if err != nil {
			WriteJSON(w, 500, map[string]any{"error": err.Error()})
			return
		}
		personID, created = p.ID, true
	} else {
		person, ok, err := s.App.Store.PersonByID(personID)
		if err != nil {
			WriteJSON(w, 500, map[string]any{"error": err.Error()})
			return
		}
		if !ok {
			WriteJSON(w, 404, map[string]any{"error": "person not found"})
			return
		}
		if person.Disabled {
			WriteJSON(w, 409, map[string]any{"error": "person is paused or deleted; the device cannot be paired to it"})
			return
		}
	}
	// Hata olursa bu çağrıda açılan kişi yetim kalmasın.
	fail := func(code int, err error) {
		if created {
			_ = s.App.Store.DeletePerson(personID)
		}
		WriteJSON(w, code, map[string]any{"error": err.Error()})
	}
	plain, prefix, err := secure.APIKey()
	if err != nil {
		fail(500, fmt.Errorf("entropy error"))
		return
	}
	ct, err := s.App.Vault.Encrypt(plain)
	if err != nil {
		fail(500, err)
		return
	}
	// Onay + anahtar yazımı tek işlemde: çift onay ikinci kez anahtarı değiştirmez.
	if err := s.App.Store.ApprovePairingWithKey(id, personID, ct, hashKey(plain), prefix, pr.PublicKey); err != nil {
		if errors.Is(err, store.ErrPairingNotPending) {
			fail(409, fmt.Errorf("pairing is already approved or no longer pending"))
			return
		}
		fail(500, err)
		return
	}
	s.App.Store.Audit("admin", "pairing_approve", "id="+id+" person="+personID)
	WriteJSON(w, 200, map[string]any{"ok": true, "person_id": personID,
		"note": "the device will receive its key once when it polls"})
}

func (s *Server) denyPairing(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	id := r.PathValue("id")
	if err := s.App.Store.DenyPairing(id); err != nil {
		WriteJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	s.App.Store.Audit("admin", "pairing_deny", "id="+id)
	WriteJSON(w, 200, map[string]any{"ok": true})
}

func certPin(path string) string {
	if path == "" {
		return ""
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	block, _ := pem.Decode(b)
	if block == nil {
		return ""
	}
	if _, err := x509.ParseCertificate(block.Bytes); err != nil {
		return ""
	}
	h, _ := devicesig.SPKIHash(block.Bytes)
	return h
}

func pinQuery(pin string) string {
	if pin == "" {
		return ""
	}
	return "&pin=" + pin
}

func pinFlag(pin string) string {
	if pin == "" {
		return ""
	}
	return " --pin " + pin
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
