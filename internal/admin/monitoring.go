package admin

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/tekinaltun/llm-router/internal/codec"
	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
	"github.com/tekinaltun/llm-router/internal/router"
	"github.com/tekinaltun/llm-router/internal/store"
)

// maxDays: istatistik/istek sorgularında en çok geriye bakılacak gün.
const maxDays = 3650

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func validStatGroup(g string) bool {
	switch g {
	case "provider", "model", "task", "person", "tier", "session":
		return true
	}
	return false
}

func (s *Server) getRequests(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	q := r.URL.Query()
	since := time.Time{}
	if d := parseInt(q.Get("days"), 0); d > 0 {
		since = time.Now().AddDate(0, 0, -clampInt(d, 1, maxDays))
	}
	f := store.RequestFilter{Limit: clampInt(parseInt(q.Get("limit"), 100), 1, 1000), PersonID: q.Get("person"),
		Provider: q.Get("provider"), Model: q.Get("model"), Task: q.Get("task"),
		SessionID: q.Get("session"), Since: since}
	reqs, err := s.App.Store.ListRequests(f)
	if err != nil {
		WriteJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	WriteJSON(w, 200, map[string]any{"requests": reqs})
}

func (s *Server) getRequest(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	id := r.PathValue("id")
	rec, attempts, err := s.App.Store.GetRequest(id)
	if errors.Is(err, sql.ErrNoRows) {
		WriteJSON(w, 404, map[string]any{"error": "request not found"})
		return
	}
	if err != nil {
		WriteJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	if rec.PersonID != "" {
		// H12: the owner looking at a guest's request is itself audited.
		s.App.Store.Audit("admin", "guest_request_view", "request="+id+" person="+rec.PersonID)
	}
	_, _, contentErr := s.App.Store.GetContent(id)
	WriteJSON(w, 200, map[string]any{"request": rec, "attempts": attempts, "content_available": contentErr == nil})
}

func (s *Server) getContent(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	id := r.PathValue("id")
	reqBody, respBody, err := s.App.Store.GetContent(id)
	if errors.Is(err, sql.ErrNoRows) {
		WriteJSON(w, 404, map[string]any{"error": "content is not stored for this request"})
		return
	}
	if err != nil {
		WriteJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	s.App.Store.Audit("admin", "content_view", "request="+id)
	// Geçerli JSON ise olduğu gibi, değilse metin olarak: geçersiz RawMessage
	// bütün yanıtı bozardı.
	var reqOut any = string(reqBody)
	if json.Valid(reqBody) {
		reqOut = json.RawMessage(reqBody)
	}
	WriteJSON(w, 200, map[string]any{"request_body": reqOut, "response_body": string(respBody)})
}

func (s *Server) getStats(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	group := r.URL.Query().Get("group")
	if group == "" {
		group = "provider"
	}
	if !validStatGroup(group) {
		WriteJSON(w, 400, map[string]any{"error": "invalid group"})
		return
	}
	days := clampInt(parseInt(r.URL.Query().Get("days"), 30), 1, maxDays)
	since := time.Now().AddDate(0, 0, -days)
	rows, err := s.App.Store.Stats(group, since)
	if err != nil {
		WriteJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	tot, err := s.App.Store.Summary(since, "")
	if err != nil {
		WriteJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	WriteJSON(w, 200, map[string]any{"group": group, "rows": rows, "totals": tot, "since": since})
}

func (s *Server) getSavings(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	days := clampInt(parseInt(r.URL.Query().Get("days"), 30), 1, maxDays)
	since := time.Now().AddDate(0, 0, -days)
	tot, _ := s.App.Store.Summary(since, "")
	cfg := s.App.Config()
	baselineModel := cfg.Routing.BaselineModel
	WriteJSON(w, 200, map[string]any{
		"baseline_model": baselineModel,
		"actual_usd":     tot.CostUSD, "baseline_usd": tot.BaselineUSD,
		"net_savings_usd": round6(tot.BaselineUSD - tot.CostUSD),
		"requests":        tot.Requests, "completed": tot.OK, "errors": tot.Errors,
		"per_completed_job": perJob(tot.CostUSD, tot.OK),
		"note":              "savings compare billed dollars against always using the baseline model; removed tokens are not counted",
	})
}

func (s *Server) getHealth(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	rows, _ := s.App.Store.ListHealth()
	cfg := s.App.Config()
	type stale struct {
		ID     string `json:"id"`
		Source string `json:"source_url"`
		Age    string `json:"verified_at"`
	}
	var stales []stale
	now := time.Now()
	for _, m := range cfg.Models {
		if m.StaleAt(now, 30*24*time.Hour) {
			stales = append(stales, stale{ID: m.ID, Source: m.SourceURL, Age: m.VerifiedAt})
		}
	}
	WriteJSON(w, 200, map[string]any{"health": rows, "stale_prices": stales})
}

// clearHealth, bekletilen modelleri yeniden denenebilir yapar (?model= tek model, yoksa hepsi).
func (s *Server) clearHealth(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	id := r.URL.Query().Get("model")
	if err := s.App.Store.ClearHealth(id); err != nil {
		WriteJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	s.App.Bus.Publish("health", map[string]any{"model": id, "failures": 0, "until": time.Time{}})
	s.App.Store.Audit("admin", "health_clear", "model="+id)
	WriteJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) getAudit(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	limit := clampInt(parseInt(r.URL.Query().Get("limit"), 200), 1, 1000)
	rows, _ := s.App.Store.ListAudit(limit)
	WriteJSON(w, 200, map[string]any{"audit": rows})
}

func (s *Server) events(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	flusher, ok := w.(http.Flusher)
	if !ok {
		WriteJSON(w, 500, map[string]any{"error": "streaming unsupported"})
		return
	}
	ch := s.App.Bus.Subscribe()
	defer s.App.Bus.Unsubscribe(ch)
	fmt.Fprintf(w, "event: hello\ndata: {\"time\":%q}\n\n", time.Now().UTC().Format(time.RFC3339))
	flusher.Flush()
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			b, _ := json.Marshal(ev.Data)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, b)
			flusher.Flush()
		case <-ticker.C:
			fmt.Fprintf(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}

// --- playground ----------------------------------------------------------

func (s *Server) playground(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var body struct {
		Format    string          `json:"format"`
		Body      json.RawMessage `json:"body"`
		SessionID string          `json:"session_id"`
		Model     string          `json:"model"`
		Task      string          `json:"task"`
		Tier      string          `json:"tier"`
		Sensitive bool            `json:"sensitive"`
	}
	if err := decode(r, &body); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	if body.Format == "" {
		body.Format = core.FormatOpenAI
	}
	raw := body.Body
	if len(raw) == 0 {
		WriteJSON(w, 400, map[string]any{"error": "body is required"})
		return
	}
	headers := map[string]string{"X-LLM-Session-Id": body.SessionID, "X-LLM-Model": body.Model,
		"X-LLM-Task": body.Task, "X-LLM-Tier": body.Tier}
	parsed, err := codec.Parse(body.Format, raw, headers)
	if err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	if parsed.Model == "" {
		parsed.Model = "auto"
	}
	d, err := s.App.Engine.Decide(router.Input{Parsed: parsed, Sensitive: body.Sensitive,
		NoPin: true, NoPersist: true, Source: "dry-run"})
	if err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	m, _ := s.App.Config().Model(d.ModelID)
	WriteJSON(w, 200, map[string]any{"decision": d, "model": m,
		"estimate": d.Estimate, "warnings": d.Warnings,
		"note": "dry run: nothing was sent and no budget was charged"})
}

// --- rules import/export -------------------------------------------------

func (s *Server) getRuleVersions(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	rows, _ := s.App.Store.ListRules()
	WriteJSON(w, 200, map[string]any{"versions": rows})
}

func (s *Server) exportRules(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	cfg := s.App.Config()
	b, _ := json.MarshalIndent(map[string]any{"version": 1, "routing": cfg.Routing,
		"exported_at": time.Now().UTC()}, "", "  ")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="llm-router-routing.json"`)
	_, _ = w.Write(b)
}

func (s *Server) importRules(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var body struct {
		Routing struct {
			config.Routing
			// İşaretçi: dosyada hiç olmayan alan boş değerden ayrılsın.
			ExplicitFallbackRoute *string `json:"explicit_fallback_route"`
			BackgroundRoute       *string `json:"background_route"`
		} `json:"routing"`
		Note string `json:"note"`
	}
	if err := decode(r, &body); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	rt := body.Routing.Routing
	if err := validRouting(rt); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	err := s.App.Update(func(c *config.Config) error {
		// Dosyada olmayan alan, gösterdiği yönlendirme duruyorsa korunur.
		rt.ExplicitFallbackRoute, rt.BackgroundRoute = c.Routing.ExplicitFallbackRoute, c.Routing.BackgroundRoute
		c.Routing = rt
		c.ClearDanglingRoutes()
		if v := body.Routing.ExplicitFallbackRoute; v != nil {
			c.Routing.ExplicitFallbackRoute = *v
		}
		if v := body.Routing.BackgroundRoute; v != nil {
			c.Routing.BackgroundRoute = *v
		}
		rt = c.Routing
		return nil
	})
	if err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	b, _ := json.Marshal(rt)
	_ = s.App.Store.SaveRules(string(b), "import: "+body.Note)
	s.App.Store.Audit("admin", "rules_import", body.Note)
	WriteJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) rollbackRules(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	rows, _ := s.App.Store.ListRules()
	for _, v := range rows {
		if v.ID != id {
			continue
		}
		var rt config.Routing
		if err := json.Unmarshal([]byte(v.Body), &rt); err != nil {
			WriteJSON(w, 400, map[string]any{"error": "stored rule is not valid JSON"})
			return
		}
		if err := validRouting(rt); err != nil {
			WriteJSON(w, 400, map[string]any{"error": err.Error()})
			return
		}
		if err := s.App.Update(func(c *config.Config) error { c.Routing = rt; return nil }); err != nil {
			WriteJSON(w, 400, map[string]any{"error": err.Error()})
			return
		}
		s.App.Store.Audit("admin", "rules_rollback", fmt.Sprint(id))
		WriteJSON(w, 200, map[string]any{"ok": true})
		return
	}
	WriteJSON(w, 404, map[string]any{"error": "version not found"})
}
