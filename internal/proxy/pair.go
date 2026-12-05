package proxy

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/tekinaltun/llm-router/internal/secure"
)

type pairRequest struct {
	Invite     string `json:"invite"`
	DeviceName string `json:"device_name"`
	PublicKey  string `json:"public_key"`
}

// pair redeems a one-time invite and creates a pending device pairing. The
// invite itself never carries a usable API key.
func (p *Proxy) pair(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if !p.App.Limiter.Allow("pair:"+ip, 10) {
		WriteError(w, coreFormatOpenAI, http.StatusTooManyRequests, "rate_limited", "too many pairing attempts", 60)
		return
	}
	if p.App.Config().Sharing.Mode == "off" {
		// Pairing on loopback is allowed for local testing; elsewhere sharing
		// must be on.
		if !isLoopback(ip) {
			WriteError(w, coreFormatOpenAI, http.StatusForbidden, "sharing_off", "sharing is off", 0)
			return
		}
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	b, _ := io.ReadAll(r.Body)
	var req pairRequest
	if err := json.Unmarshal(b, &req); err != nil || req.Invite == "" {
		WriteError(w, coreFormatOpenAI, http.StatusBadRequest, "invalid_request", "invite and device_name are required", 0)
		return
	}
	personID, _, ok, err := p.App.Store.RedeemInvite(secure.HashToken(strings.TrimSpace(req.Invite)))
	if err != nil {
		WriteError(w, coreFormatOpenAI, http.StatusInternalServerError, "pairing_error", "could not redeem invite", 0)
		return
	}
	if !ok {
		WriteError(w, coreFormatOpenAI, http.StatusBadRequest, "invalid_invite", "invite is invalid, used or expired", 0)
		return
	}
	id, err := secure.RandomToken(12)
	if err != nil {
		WriteError(w, coreFormatOpenAI, http.StatusInternalServerError, "pairing_error", "entropy error", 0)
		return
	}
	secret, err := secure.RandomToken(24)
	if err != nil {
		WriteError(w, coreFormatOpenAI, http.StatusInternalServerError, "pairing_error", "entropy error", 0)
		return
	}
	if err := p.App.Store.CreatePairing(id, secure.HashToken(secret), secure.HashToken(req.Invite),
		req.DeviceName, req.PublicKey, personID, time.Now().Add(15*time.Minute)); err != nil {
		WriteError(w, coreFormatOpenAI, http.StatusInternalServerError, "pairing_error", "could not create pairing", 0)
		return
	}
	_ = personID
	p.App.Store.Audit("pairing", "pair_requested", "device="+req.DeviceName+" ip="+ip)
	WriteJSON(w, 202, map[string]any{"pairing_id": id, "secret": secret, "status": "pending",
		"poll": "/v1/pair/" + id})
}

func (p *Proxy) pairStatus(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/v1/pair/")
	if id == "" {
		WriteError(w, coreFormatOpenAI, 400, "invalid_request", "pairing id missing", 0)
		return
	}
	secret := r.URL.Query().Get("secret")
	if secret == "" {
		secret = r.Header.Get("X-Pairing-Secret")
	}
	pr, keyCipher, ok, err := p.App.Store.PairingBySecret(secure.HashToken(secret))
	if err != nil || !ok || pr.ID != id {
		WriteError(w, coreFormatOpenAI, http.StatusNotFound, "not_found", "pairing not found", 0)
		return
	}
	if pr.Delivered {
		WriteError(w, coreFormatOpenAI, http.StatusGone, "delivered", "pairing secret already delivered", 0)
		return
	}
	switch pr.Status {
	case "pending":
		WriteJSON(w, 200, map[string]any{"status": "pending"})
	case "denied":
		WriteJSON(w, 200, map[string]any{"status": "denied"})
	case "approved":
		plain, err := p.App.Vault.Decrypt(keyCipher)
		if err != nil {
			WriteError(w, coreFormatOpenAI, 500, "pairing_error", "key delivery failed", 0)
			return
		}
		p.App.Store.MarkPairingDelivered(pr.ID)
		p.App.Store.Audit("pairing", "key_delivered", "id="+pr.ID)
		WriteJSON(w, 200, map[string]any{"status": "approved", "api_key": plain,
			"base_url": p.publicBaseURL(r), "person_id": pr.PersonID})
	default:
		WriteError(w, coreFormatOpenAI, 409, "bad_state", "unknown pairing state", 0)
	}
}

const coreFormatOpenAI = "openai"

func (p *Proxy) publicBaseURL(r *http.Request) string {
	cfg := p.App.Config()
	scheme := "http"
	if cfg.Sharing.TLSEnabled {
		scheme = "https"
	}
	host := r.Host
	if len(cfg.Sharing.PublicHosts) > 0 {
		host = cfg.Sharing.PublicHosts[0]
	}
	return scheme + "://" + host + "/v1"
}
