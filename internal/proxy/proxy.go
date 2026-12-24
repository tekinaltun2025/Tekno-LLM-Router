package proxy

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/tekinaltun/llm-router/internal/codec"
	"github.com/tekinaltun/llm-router/internal/core"
	"github.com/tekinaltun/llm-router/internal/limits"
	"github.com/tekinaltun/llm-router/internal/router"
	"github.com/tekinaltun/llm-router/internal/state"
	"github.com/tekinaltun/llm-router/internal/store"
)

type Proxy struct {
	App *state.App
}

func New(app *state.App) *Proxy { return &Proxy{App: app} }

const maxBody = 32 << 20

func newRequestID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return "req_" + hex.EncodeToString(b)
}

// APIHandler returns the public API surface. Every listener gets its own
// requireAuth/source pair; no admin route exists here.
func (p *Proxy) APIHandler(requireAuth bool, source string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		p.handle(w, r, core.FormatOpenAI, requireAuth, source)
	})
	mux.HandleFunc("POST /v1/messages", func(w http.ResponseWriter, r *http.Request) {
		p.handle(w, r, core.FormatAnthropic, requireAuth, source)
	})
	mux.HandleFunc("POST /v1/messages/count_tokens", func(w http.ResponseWriter, r *http.Request) {
		p.countTokens(w, r, requireAuth, source)
	})
	mux.HandleFunc("POST /v1/responses", func(w http.ResponseWriter, r *http.Request) {
		p.handle(w, r, core.FormatResponses, requireAuth, source)
	})
	mux.HandleFunc("POST /v1beta/models/", func(w http.ResponseWriter, r *http.Request) {
		p.handleGemini(w, r, requireAuth, source)
	})
	mux.HandleFunc("GET /v1/models", func(w http.ResponseWriter, r *http.Request) {
		p.models(w, r, requireAuth)
	})
	// Gemini istemcileri model listesini bu yoldan ister.
	mux.HandleFunc("GET /v1beta/models", func(w http.ResponseWriter, r *http.Request) {
		p.geminiModels(w, r, requireAuth)
	})
	mux.HandleFunc("GET /v1/usage/me", func(w http.ResponseWriter, r *http.Request) {
		p.usageMe(w, r, requireAuth)
	})
	mux.HandleFunc("POST /v1/pair", func(w http.ResponseWriter, r *http.Request) {
		p.pair(w, r)
	})
	mux.HandleFunc("GET /v1/pair/", func(w http.ResponseWriter, r *http.Request) {
		p.pairStatus(w, r)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, 200, map[string]any{"ok": true, "version": p.App.Version, "time": time.Now().UTC()})
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		WriteError(w, core.FormatOpenAI, 404, "not_found", "unknown endpoint", 0)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = WithSource(r, source)
		mux.ServeHTTP(w, r)
	})
}

func (p *Proxy) readBody(w http.ResponseWriter, r *http.Request, format string) ([]byte, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	b, err := io.ReadAll(r.Body)
	if err != nil {
		WriteError(w, format, 413, "body_too_large", "request body exceeds 32 MiB", 0)
		return nil, false
	}
	if len(b) == 0 {
		WriteError(w, format, 400, "empty_body", "request body is empty", 0)
		return nil, false
	}
	return b, true
}

func (p *Proxy) handle(w http.ResponseWriter, r *http.Request, format string, requireAuth bool, source string) {
	raw, ok := p.readBody(w, r, format)
	if !ok {
		return
	}
	principal, ok := p.authenticate(w, r, format, requireAuth, raw)
	if !ok {
		return
	}
	release, ok := p.App.Limiter.Acquire("conc:"+principalKey(principal), principal.Person.MaxConcurrency)
	if !ok {
		WriteError(w, format, 429, "concurrency_limited", "too many concurrent requests for this key", 1)
		return
	}
	defer release()
	headers := routingHeaders(r)
	parsed, err := codec.Parse(format, raw, headers)
	if err != nil {
		WriteError(w, format, 400, "invalid_request", err.Error(), 0)
		return
	}
	if parsed.Model == "" {
		WriteError(w, format, 400, "missing_model", "request must include a model", 0)
		return
	}
	if parsed.Stream && (format == core.FormatResponses || format == core.FormatGemini) {
		WriteError(w, format, 501, "streaming_not_implemented", "streaming translation for this inbound format is not implemented yet; use non-streaming", 0)
		return
	}
	sensitive := isSensitiveRequest(r)
	reqID := newRequestID()
	started := time.Now().UTC()

	d, model, err := p.plan(parsed, principal, sensitive, reqID, source)
	if err != nil {
		p.recordNoRoute(principal, parsed, reqID, started, source, err)
		p.writePlanError(w, format, err, reqID)
		return
	}
	// Exact-match response cache is per person and per route.
	if p.App.Config().Features.ResponseCache && !parsed.Stream {
		key := cacheKey(parsed.Format, principal.ID, d.ModelID, raw)
		if c, ok, _ := p.App.Store.CacheGet(key); ok {
			p.App.Limits.AdjustPerson(principal.ID, parsed.EstTokens+limitOutputEstimate(parsed, p.App.Config().Routing.OutputReserveTokens), 0)
			p.replayCache(w, c, d, model, principal, reqID, started, parsed)
			return
		}
	}
	p.execute(w, r, parsed, principal, d, model, reqID, started, source)
}

// routingHeaders, yönlendirmeyi etkileyen istemci başlıklarını toplar
// (tüm giriş biçimlerinde ortak).
func routingHeaders(r *http.Request) map[string]string {
	return map[string]string{
		"X-LLM-Session-Id":         r.Header.Get("X-LLM-Session-Id"),
		"X-Session-Id":             r.Header.Get("X-Session-Id"),
		"X-Claude-Code-Session-Id": r.Header.Get("X-Claude-Code-Session-Id"),
		"X-LLM-Task":               r.Header.Get("X-LLM-Task"),
		"X-LLM-Tier":               r.Header.Get("X-LLM-Tier"),
		"X-LLM-Model":              r.Header.Get("X-LLM-Model"),
	}
}

func isSensitiveRequest(r *http.Request) bool {
	v := r.Header.Get("X-LLM-Sensitive")
	return strings.EqualFold(v, "1") || strings.EqualFold(v, "true")
}

func principalKey(p *Principal) string {
	if p.ID != "" {
		return p.ID
	}
	return "owner"
}

func (p *Proxy) plan(parsed *core.ChatRequest, principal *Principal, sensitive bool, reqID, source string) (*core.Decision, core.Model, error) {
	cfg := p.App.Config()
	estTokens := parsed.EstTokens + limitOutputEstimate(parsed, cfg.Routing.OutputReserveTokens)
	if principal.ID != "" {
		if err := p.App.Limits.CheckPerson(limits.PersonLimits{ID: principal.ID,
			DailyRequests: principal.Person.DailyRequests, MonthlyRequests: principal.Person.MonthlyRequests,
			DailyTokens: principal.Person.DailyTokens, MonthlyTokens: principal.Person.MonthlyTokens}, estTokens); err != nil {
			p.App.Limits.ReleasePerson(principal.ID, estTokens)
			return nil, core.Model{}, err
		}
	}
	d, err := p.App.Engine.Decide(router.Input{Parsed: parsed, PersonID: principal.ID,
		AllowModels: principal.Person.AllowedModels, Source: source, Sensitive: sensitive, Guest: principal.ID != ""})
	if err != nil {
		p.App.Limits.ReleasePerson(principal.ID, estTokens)
		return nil, core.Model{}, err
	}
	d.RequestID = reqID
	m, ok := cfg.Model(d.ModelID)
	if !ok {
		p.App.Limits.ReleasePerson(principal.ID, estTokens)
		return nil, core.Model{}, fmt.Errorf("selected model %s missing from catalog", d.ModelID)
	}
	return d, m, nil
}

func limitOutputEstimate(p *core.ChatRequest, fallback int64) int64 {
	out := p.MaxTokens
	if out <= 0 {
		out = fallback
	}
	if out < 1 {
		out = 1
	}
	if out > 8192 {
		out = 8192
	}
	return out
}

// recordNoRoute, aday kalmayan isteği tam eleme listesiyle istek kaydına yazar;
// istemciye yalnız kısa neden gider.
func (p *Proxy) recordNoRoute(pr *Principal, parsed *core.ChatRequest, reqID string, started time.Time, source string, err error) {
	if !errors.Is(err, router.ErrNoCandidate) {
		return
	}
	rec := core.RequestRecord{ID: reqID, TS: started, PersonID: pr.ID, PersonName: pr.Name, AppID: pr.Kind,
		Source: source, InboundFormat: parsed.Format, Provider: "-", Model: parsed.Model, Stream: parsed.Stream,
		Status: "error", HTTPStatus: 503, Error: err.Error()}
	if e := p.App.Store.InsertRequest(rec); e != nil {
		p.App.Store.Audit("router", "record_error", e.Error())
		return
	}
	p.App.Bus.Publish("request", rec)
}

func (p *Proxy) writePlanError(w http.ResponseWriter, format string, err error, reqID string) {
	w.Header().Set("X-LLM-Request-Id", reqID)
	switch {
	case errors.Is(err, router.ErrUnknownModel):
		WriteError(w, format, 400, "unknown_model", err.Error()+" — use auto or a model id from /v1/models", 0)
	case errors.Is(err, limits.ErrPersonDailyRequests), errors.Is(err, limits.ErrPersonMonthlyRequests),
		errors.Is(err, limits.ErrPersonDailyTokens), errors.Is(err, limits.ErrPersonMonthlyTokens):
		WriteError(w, format, 429, "person_limit_reached", err.Error(), limits.RetryAfter())
	case errors.Is(err, router.ErrNoCandidate):
		msg := err.Error()
		var nc *router.NoCandidateError
		if errors.As(err, &nc) {
			msg = "Uygun model yok: " + router.FormatCounts(router.ReasonCounts(nc.Rejected)) +
				". Ayrıntı router yönetim ekranındaki istek kaydında."
		}
		WriteError(w, format, 503, "no_route", msg, 30)
	default:
		WriteError(w, format, 400, "routing_error", err.Error(), 0)
	}
}

func cacheKey(format, person, model string, raw []byte) string {
	h := sha256.New()
	h.Write([]byte(format))
	h.Write([]byte{0})
	h.Write([]byte(person))
	h.Write([]byte{0})
	h.Write([]byte(model))
	h.Write([]byte{0})
	h.Write(raw)
	return hex.EncodeToString(h.Sum(nil))
}

func (p *Proxy) replayCache(w http.ResponseWriter, c store.CachedResponse, d *core.Decision, m core.Model, pr *Principal, reqID string, started time.Time, parsed *core.ChatRequest) {
	p.setDecisionHeaders(w, d, m, 0, true, 0)
	w.Header().Set("X-LLM-Cache", "hit")
	ct := "application/json"
	if c.Headers != "" {
		ct = c.Headers
	}
	w.Header().Set("Content-Type", ct)
	w.WriteHeader(c.Status)
	_, _ = w.Write(c.Body)
	rec := p.baseRecord(d, m, pr, reqID, started, parsed)
	rec.Status = "ok"
	rec.HTTPStatus = c.Status
	rec.CacheHit = true
	rec.Cost = core.Cost{Currency: "USD"}
	if err := p.App.Store.InsertRequest(rec); err != nil {
		return
	}
	p.App.Bus.Publish("request", rec)
}

func (p *Proxy) baseRecord(d *core.Decision, m core.Model, pr *Principal, reqID string, started time.Time, parsed *core.ChatRequest) core.RequestRecord {
	return core.RequestRecord{
		ID: reqID, TS: started, SessionID: d.SessionID, PersonID: pr.ID, PersonName: pr.Name,
		AppID: pr.Kind, Source: "", InboundFormat: parsed.Format, Task: d.Task, Tier: d.Tier,
		Effort: d.Effort, Provider: d.Provider, Model: d.ModelID, UpstreamModel: m.UpstreamID,
		Rule: d.Rule, Reason: d.Reason, Manual: d.Manual, Stream: parsed.Stream,
		EstimateUSD: d.Estimate.ColdUSD,
	}
}

func (p *Proxy) setDecisionHeaders(w http.ResponseWriter, d *core.Decision, m core.Model, cost float64, estimated bool, attempts int) {
	h := w.Header()
	h.Set("X-LLM-Request-Id", d.RequestID)
	h.Set("X-LLM-Provider", d.Provider)
	h.Set("X-LLM-Model", m.UpstreamID)
	h.Set("X-LLM-Model-ID", m.ID)
	h.Set("X-LLM-Task", d.Task)
	h.Set("X-LLM-Tier", d.Tier)
	h.Set("X-LLM-Effort", d.Effort)
	h.Set("X-LLM-Rule", d.Rule)
	h.Set("X-LLM-Reason", asciiHeader(d.Reason))
	h.Set("X-LLM-Reason-B64", b64(d.Reason))
	if d.SessionID != "" {
		h.Set("X-LLM-Session-Id", d.SessionID)
	}
	if d.Pinned {
		h.Set("X-LLM-Session-Pinned", "1")
	}
	if d.Manual {
		h.Set("X-LLM-Manual", "1")
	}
	h.Set("X-LLM-Attempts", fmt.Sprint(attempts))
	if len(d.Warnings) > 0 {
		h.Set("X-LLM-Warning-B64", b64(strings.Join(d.Warnings, " | ")))
	}
}

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func asciiHeader(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 32 || r > 126 {
			b.WriteByte('?')
		} else {
			b.WriteRune(r)
		}
	}
	v := b.String()
	if len(v) > 900 {
		v = v[:900]
	}
	return v
}

func (p *Proxy) countTokens(w http.ResponseWriter, r *http.Request, requireAuth bool, source string) {
	raw, ok := p.readBody(w, r, core.FormatAnthropic)
	if !ok {
		return
	}
	if _, ok := p.authenticate(w, r, core.FormatAnthropic, requireAuth, raw); !ok {
		return
	}
	if !ok {
		return
	}
	parsed, err := codec.Parse(core.FormatAnthropic, raw, nil)
	if err != nil {
		WriteError(w, core.FormatAnthropic, 400, "invalid_request", err.Error(), 0)
		return
	}
	w.Header().Set("X-LLM-Estimated", "1")
	WriteJSON(w, 200, map[string]any{"input_tokens": parsed.EstTokens})
}

func (p *Proxy) handleGemini(w http.ResponseWriter, r *http.Request, requireAuth bool, source string) {
	// Path: /v1beta/models/{model}:generateContent
	rest := strings.TrimPrefix(r.URL.Path, "/v1beta/models/")
	model, action := rest, ""
	if i := strings.Index(rest, ":"); i >= 0 {
		model, action = rest[:i], rest[i+1:]
	}
	switch action {
	case "generateContent", "streamGenerateContent", "countTokens":
	default:
		WriteError(w, core.FormatGemini, 404, "not_found", "unsupported Gemini action: "+action, 0)
		return
	}
	raw, ok := p.readBody(w, r, core.FormatGemini)
	if !ok {
		return
	}
	principal, ok := p.authenticate(w, r, core.FormatGemini, requireAuth, raw)
	if !ok {
		return
	}
	if action == "countTokens" {
		// Üretim yok: yalnızca yerel tahmin, sağlayıcıya istek ve sayaç yok.
		parsed, err := codec.Parse(core.FormatGemini, raw, nil)
		if err != nil {
			WriteError(w, core.FormatGemini, 400, "invalid_request", err.Error(), 0)
			return
		}
		w.Header().Set("X-LLM-Estimated", "1")
		WriteJSON(w, 200, map[string]any{"totalTokens": parsed.EstTokens})
		return
	}
	release, ok := p.App.Limiter.Acquire("conc:"+principalKey(principal), principal.Person.MaxConcurrency)
	if !ok {
		WriteError(w, core.FormatGemini, 429, "concurrency_limited", "too many concurrent requests", 1)
		return
	}
	defer release()
	headers := routingHeaders(r)
	parsed, err := codec.Parse(core.FormatGemini, raw, headers)
	if err != nil {
		WriteError(w, core.FormatGemini, 400, "invalid_request", err.Error(), 0)
		return
	}
	parsed.Model = model
	if action == "streamGenerateContent" {
		parsed.Stream = true
	}
	if parsed.Model == "" {
		WriteError(w, core.FormatGemini, 400, "missing_model", "model missing from path", 0)
		return
	}
	if parsed.Stream {
		WriteError(w, core.FormatGemini, 501, "streaming_not_implemented", "streaming Gemini translation is not implemented yet; use generateContent", 0)
		return
	}
	reqID := newRequestID()
	started := time.Now().UTC()
	d, m, err := p.plan(parsed, principal, isSensitiveRequest(r), reqID, source)
	if err != nil {
		p.recordNoRoute(principal, parsed, reqID, started, source, err)
		p.writePlanError(w, core.FormatGemini, err, reqID)
		return
	}
	p.execute(w, r, parsed, principal, d, m, reqID, started, source)
}

func (p *Proxy) models(w http.ResponseWriter, r *http.Request, requireAuth bool) {
	pr, ok := p.authenticate(w, r, core.FormatOpenAI, requireAuth, nil)
	if !ok {
		return
	}
	cfg := p.App.Config()
	type item struct {
		ID      string `json:"id"`
		Object  string `json:"object"`
		OwnedBy string `json:"owned_by"`
		Created int64  `json:"created"`
	}
	seen := map[string]bool{}
	var data []item
	add := func(id, owner string) {
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		data = append(data, item{ID: id, Object: "model", OwnedBy: owner, Created: 0})
	}

	// 1) Kullanıcı tanımlı yönlendirme grupları EN ÜSTTE (code, chat, auto…).
	for _, r := range cfg.Routing.Routes {
		add(r.Name, "tekno-route")
	}
	// 2) Klasik kademe kısayolları.
	for _, alias := range []string{"auto", "auto/ekonomik", "auto/dengeli", "auto/en-iyi"} {
		add(alias, "tekno-route")
	}
	// 3) Tüm sağlayıcıların modelleri: "provider/model" ve eagerly upstream kimliği.
	providerName := map[string]string{}
	providerOn := map[string]bool{}
	for _, pv := range cfg.Providers {
		providerName[pv.ID] = pv.Name
		providerOn[pv.ID] = pv.Enabled
	}
	for _, m := range cfg.Models {
		if !m.Enabled || !providerOn[m.ProviderID] {
			continue
		}
		if len(pr.Person.AllowedModels) > 0 && !contains(pr.Person.AllowedModels, m.ID) {
			continue
		}
		// Tek kanonik kimlik: "sağlayıcı/model". Upstream kimlikleri yalnız
		// istek çözümlemesinde kullanılır; listede tekrar eden kopya üretmez.
		add(m.ID, providerName[m.ProviderID])
	}
	WriteJSON(w, 200, map[string]any{"object": "list", "data": data})
}

// geminiModels, /v1beta/models için Gemini biçiminde liste döner.
// Sıra OpenAI ucuyla aynıdır: önce yönlendirme grupları, sonra tüm modeller.
func (p *Proxy) geminiModels(w http.ResponseWriter, r *http.Request, requireAuth bool) {
	pr, ok := p.authenticate(w, r, core.FormatGemini, requireAuth, nil)
	if !ok {
		return
	}
	cfg := p.App.Config()
	providerName := map[string]string{}
	providerOn := map[string]bool{}
	for _, pv := range cfg.Providers {
		providerName[pv.ID] = pv.Name
		providerOn[pv.ID] = pv.Enabled
	}
	type gmodel struct {
		Name        string `json:"name"`
		DisplayName string `json:"displayName"`
		Description string `json:"description,omitempty"`
	}
	seen := map[string]bool{}
	out := []gmodel{}
	add := func(id, display, desc string) {
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, gmodel{Name: "models/" + id, DisplayName: display, Description: desc})
	}
	for _, rt := range cfg.Routing.Routes {
		add(rt.Name, rt.Name+" (route)", "Tekno LLM Router route")
	}
	for _, alias := range []string{"auto", "auto/ekonomik", "auto/dengeli", "auto/en-iyi"} {
		add(alias, alias, "Tekno LLM Router alias")
	}
	for _, m := range cfg.Models {
		if !m.Enabled || !providerOn[m.ProviderID] {
			continue
		}
		if len(pr.Person.AllowedModels) > 0 && !contains(pr.Person.AllowedModels, m.ID) {
			continue
		}
		name := providerName[m.ProviderID]
		display := m.DisplayName
		if name != "" {
			display = name + " · " + m.DisplayName
		}
		add(m.ID, display, "Provider: "+name)
	}
	WriteJSON(w, 200, map[string]any{"models": out})
}

func contains(xs []string, v string) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

func (p *Proxy) usageMe(w http.ResponseWriter, r *http.Request, requireAuth bool) {
	pr, ok := p.authenticate(w, r, core.FormatOpenAI, requireAuth, nil)
	if !ok {
		return
	}
	if pr.Owner {
		WriteJSON(w, 200, map[string]any{"owner": true, "message": "owner usage is visible in the admin screen"})
		return
	}
	day, month := p.App.Budget.PersonSpent(pr.ID)
	requests, _ := p.App.Store.ListRequests(store.RequestFilter{Limit: 50, PersonID: pr.ID})
	// Hata ayrıntısı model/sağlayıcı adı ve upstream metni taşır; yalnız yönetim ekranında görünür.
	for i := range requests {
		requests[i].Error = ""
	}
	WriteJSON(w, 200, map[string]any{
		"person": pr.Name, "id": pr.ID, "day_usd": day, "month_usd": month,
		"daily_limit": pr.Person.DailyUSD, "monthly_limit": pr.Person.MonthlyUSD,
		"remaining_day": maxf(0, pr.Person.DailyUSD-day), "remaining_month": maxf(0, pr.Person.MonthlyUSD-month),
		"requests": requests,
	})
}

func maxf(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

// sseFlush is used by the streaming path.
func sseFlush(w http.ResponseWriter) func() {
	rc := http.NewResponseController(w)
	return func() { _ = rc.Flush() }
}

var _ = context.Background
