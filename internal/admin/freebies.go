package admin

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"

	"github.com/tekinaltun/llm-router/internal/freebie"
)

// scanMu, ücretli freebie taramasının eşzamanlılığını tek ile sınırlar.
var scanMu sync.Mutex

func (s *Server) getFreebies(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	cfg := s.App.Config()
	raw, _ := s.App.Store.ListCandidates()
	cands := make([]json.RawMessage, 0, len(raw))
	cands = append(cands, raw...)
	scanner := freebie.New(s.App)
	quotas := map[string]any{}
	for _, p := range cfg.Providers {
		if p.FreeTier {
			d, m := scanner.QuotaRemaining(p)
			quotas[p.ID] = map[string]any{"day_remaining": d, "minute_remaining": m,
				"trains_on_data": p.TrainsOnData, "enabled": p.Enabled}
		}
	}
	WriteJSON(w, 200, map[string]any{"sources": cfg.Freebies.Sources, "candidates": cands,
		"allow_web_search": cfg.Freebies.AllowWebSearch, "scan_model": cfg.Freebies.ScanModel,
		"max_scan_usd": cfg.Freebies.MaxScanUSD, "quota": quotas})
}

func (s *Server) scanFreebies(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var body struct {
		Sources     []string `json:"sources"`
		ConfirmCost bool     `json:"confirm_cost"`
	}
	if err := decode(r, &body); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	scanner := freebie.New(s.App)
	est := scanner.Estimate(body.Sources)
	if !body.ConfirmCost {
		WriteJSON(w, 200, map[string]any{"requires_confirmation": true, "estimate": est,
			"message": "This is the model and estimated cost. Confirm to run the scan."})
		return
	}
	// Aynı anda tek tarama: çift tıklama iki ücretli taramaya dönüşmesin.
	if !scanMu.TryLock() {
		WriteJSON(w, 409, map[string]any{"error": "a scan is already running", "estimate": est})
		return
	}
	defer scanMu.Unlock()
	cands, est, err := scanner.Scan(r.Context(), body.Sources)
	if err != nil {
		WriteJSON(w, 502, map[string]any{"error": err.Error(), "estimate": est})
		return
	}
	s.App.Store.Audit("admin", "freebie_scan", "sources="+join(body.Sources))
	WriteJSON(w, 200, map[string]any{"candidates": cands, "estimate": est})
}

func (s *Server) searchFreebies(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var body struct {
		Query string `json:"query"`
	}
	if err := decode(r, &body); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	scanner := freebie.New(s.App)
	var cands []freebie.Candidate
	var est freebie.Estimate
	var warn string
	var err error
	if strings.TrimSpace(body.Query) == "" {
		cands, est, warn, err = scanner.SearchBroad(r.Context())
	} else {
		cands, est, err = scanner.Search(body.Query)
	}
	if err != nil {
		WriteJSON(w, 502, map[string]any{"error": err.Error(), "estimate": est, "candidates": cands, "warning": warn})
		return
	}
	WriteJSON(w, 200, map[string]any{"candidates": cands, "estimate": est, "warning": warn,
		"note": "Internet search ran only for this click. No API key, prompt or local file was sent."})
}

func (s *Server) addFreebies(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := decode(r, &body); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	if len(body.IDs) == 0 {
		WriteJSON(w, 400, map[string]any{"error": "select at least one result"})
		return
	}
	scanner := freebie.New(s.App)
	res, err := scanner.AddMany(body.IDs)
	if err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	WriteJSON(w, 200, map[string]any{"ok": true, "results": res,
		"next": "Selected providers were created disabled. Enter a key and run a connection test before enabling them."})
}

func (s *Server) addFreebie(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	id := r.PathValue("id")
	scanner := freebie.New(s.App)
	providerID, err := scanner.Add(id)
	if err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	WriteJSON(w, 200, map[string]any{"ok": true, "provider_id": providerID,
		"next": "enter the API key on the Providers screen and run a connection test; the card stays disabled until it passes"})
}

func (s *Server) blockFreebie(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	id := r.PathValue("id")
	raws, _ := s.App.Store.ListCandidates()
	for _, raw := range raws {
		var c freebie.Candidate
		if json.Unmarshal(raw, &c) == nil && c.ID == id {
			c.Status = "blocked"
			b, _ := json.Marshal(c)
			if err := s.App.Store.SaveCandidate(c.ID, string(b), "blocked", c.SourceURL); err != nil {
				WriteJSON(w, 500, map[string]any{"error": err.Error()})
				return
			}
			s.App.Store.Audit("admin", "freebie_block", "candidate="+id)
			WriteJSON(w, 200, map[string]any{"ok": true})
			return
		}
	}
	WriteJSON(w, 404, map[string]any{"error": "candidate not found"})
}

func join(xs []string) string {
	out := ""
	for i, x := range xs {
		if i > 0 {
			out += ","
		}
		out += x
	}
	return out
}
