package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
	"github.com/tekinaltun/llm-router/internal/guard"
)

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var body struct {
		Language string           `json:"language"`
		Theme    string           `json:"theme"`
		Logging  *config.Logging  `json:"logging"`
		Features *config.Features `json:"features"`
		Connect  *config.Connect  `json:"connect"`
		Consent  *bool            `json:"consent"`
		Freebies *config.Freebies `json:"freebies"`
	}
	if err := decode(r, &body); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	err := s.App.Update(func(c *config.Config) error {
		if body.Language != "" {
			if body.Language != "tr" && body.Language != "en" {
				return fmt.Errorf("language must be tr or en")
			}
			c.Language = body.Language
		}
		if body.Theme != "" {
			if !config.ValidTheme(body.Theme) {
				return fmt.Errorf("theme must be sinyal, sinyal-gece, prizma or klasik")
			}
			c.Theme = body.Theme
		}
		if body.Logging != nil {
			if body.Logging.RetentionDays <= 0 || body.Logging.RetentionDays > 3650 {
				return fmt.Errorf("retention must be 1..3650 days")
			}
			if body.Logging.ContentOptIn && body.Logging.ContentMinutes <= 0 {
				return fmt.Errorf("content log duration must be positive")
			}
			c.Logging = *body.Logging
			c.Logging.MetadataOnly = !body.Logging.ContentOptIn
		}
		if body.Features != nil {
			c.Features = *body.Features
		}
		if body.Freebies != nil {
			if body.Freebies.MaxScanUSD < 0 {
				return fmt.Errorf("max_scan_usd must not be negative")
			}
			c.Freebies = *body.Freebies
		}
		if body.Consent != nil {
			c.Consent.Accepted = *body.Consent
			if *body.Consent {
				c.Consent.AcceptedAt = time.Now().UTC().Format(time.RFC3339)
			}
		}
		if body.Connect != nil {
			if body.Connect.ListenHost != "" && body.Connect.ListenHost != "127.0.0.1" {
				return fmt.Errorf("connect bridge must listen on 127.0.0.1")
			}
			c.Connect = *body.Connect
		}
		return nil
	})
	if err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	s.App.Store.Audit("admin", "settings_update", "")
	WriteJSON(w, 200, map[string]any{"ok": true})
}

type providerView struct {
	Provider   config.Provider `json:"provider"`
	KeyPresent bool            `json:"key_present"`
	KeySource  string          `json:"key_source"`
	KeyHint    string          `json:"key_hint"`
	EnvSet     bool            `json:"env_set"`
	Approved   bool            `json:"approved"`
}

func (s *Server) getProviders(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	cfg := s.App.Config()
	var out []providerView
	for _, p := range cfg.Providers {
		_, hint, ok, _ := s.App.Store.ProviderSecret(p.ID)
		envSet := p.EnvVar != "" && strings.TrimSpace(os.Getenv(p.EnvVar)) != ""
		src := "missing"
		if envSet {
			src = "env:" + p.EnvVar
		} else if ok {
			src = "stored"
		}
		out = append(out, providerView{Provider: p, KeyPresent: envSet || ok, KeySource: src,
			KeyHint: hint, EnvSet: envSet, Approved: s.isApproved(p.ID, p.BaseURL)})
	}
	WriteJSON(w, 200, map[string]any{"providers": out})
}

func approvalKey(id, base string) string { return id + "|" + strings.TrimRight(base, "/") }

func (s *Server) isApproved(id, base string) bool {
	if base == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	exp, ok := s.approvals[approvalKey(id, base)]
	return ok && time.Now().Before(exp)
}

func (s *Server) markApproved(id, base string) {
	s.mu.Lock()
	s.approvals[approvalKey(id, base)] = time.Now().Add(30 * time.Minute)
	s.mu.Unlock()
}

func (s *Server) putProviders(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var body struct {
		Providers []config.Provider `json:"providers"`
	}
	if err := decode(r, &body); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	current := s.App.Config()
	cur := map[string]config.Provider{}
	for _, p := range current.Providers {
		cur[p.ID] = p
	}
	for _, p := range body.Providers {
		if p.ID == "" || p.Name == "" {
			WriteJSON(w, 400, map[string]any{"error": "provider id and name are required"})
			return
		}
		if p.Kind != "anthropic" && p.Kind != "openai" && p.Kind != "google" &&
			p.Kind != "dashscope" && p.Kind != "openrouter" && p.Kind != "lmstudio" && p.Kind != "claudecode" && p.Kind != "custom" {
			WriteJSON(w, 400, map[string]any{"error": "unknown provider kind " + p.Kind})
			return
		}
		if p.AuthStyle != "bearer" && p.AuthStyle != "x-api-key" && p.AuthStyle != "none" {
			WriteJSON(w, 400, map[string]any{"error": "unknown auth style"})
			return
		}
		if p.Enabled && p.BaseURL == "" {
			WriteJSON(w, 400, map[string]any{"error": "enabled provider needs a base URL"})
			return
		}
		old, exists := cur[p.ID]
		if p.Kind == "custom" && p.Enabled {
			if !exists || strings.TrimRight(old.BaseURL, "/") != strings.TrimRight(p.BaseURL, "/") || old.Kind != "custom" {
				if !s.isApproved(p.ID, p.BaseURL) {
					WriteJSON(w, 400, map[string]any{"error": "custom provider address must be tested and approved first"})
					return
				}
			}
			if err := guard.ValidateUpstreamURL(p.BaseURL, p.AllowPrivate); err != nil {
				WriteJSON(w, 400, map[string]any{"error": "address rejected: " + err.Error()})
				return
			}
		}
	}
	err := s.App.Update(func(c *config.Config) error {
		c.Providers = body.Providers
		return nil
	})
	if err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	s.App.Store.Audit("admin", "providers_update", "")
	WriteJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) putProviderKey(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	id := r.PathValue("id")
	cfg := s.App.Config()
	if _, ok := cfg.Provider(id); !ok {
		WriteJSON(w, 404, map[string]any{"error": "provider not found"})
		return
	}
	var body struct {
		APIKey string `json:"api_key"`
	}
	if err := decode(r, &body); err != nil || strings.TrimSpace(body.APIKey) == "" {
		WriteJSON(w, 400, map[string]any{"error": "api_key required"})
		return
	}
	hint, err := s.App.Registry.SetSecret(id, strings.TrimSpace(body.APIKey))
	if err != nil {
		WriteJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	s.App.Store.Audit("admin", "provider_key_set", "provider="+id)
	WriteJSON(w, 200, map[string]any{"ok": true, "key_hint": hint})
}

func (s *Server) deleteProviderKey(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	id := r.PathValue("id")
	s.App.Registry.DeleteSecret(id)
	s.App.Store.Audit("admin", "provider_key_deleted", "provider="+id)
	WriteJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) testProvider(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	id := r.PathValue("id")
	cfg := s.App.Config()
	p, ok := cfg.Provider(id)
	if !ok {
		WriteJSON(w, 404, map[string]any{"error": "provider not found"})
		return
	}
	ids, err := s.App.Registry.TestConnection(r.Context(), id)
	if err != nil {
		s.App.Store.Audit("admin", "provider_test_failed", "provider="+id)
		WriteJSON(w, 502, map[string]any{"ok": false, "error": err.Error(), "latency_ms": ids})
		return
	}
	if p.Kind == "custom" {
		s.markApproved(p.ID, p.BaseURL)
	}
	added := 0
	if p.Kind == "lmstudio" || p.Kind == "custom" {
		dr, _ := s.discoverModels(r.Context(), p)
		added = dr.Added
	}
	s.App.Store.Audit("admin", "provider_test_ok", "provider="+id)
	WriteJSON(w, 200, map[string]any{"ok": true, "latency_ms": ids, "approved": p.Kind == "custom", "models_added": added})
}

// discoverModels pulls the OpenAI-compatible /v1/models list into the config so
// a local or custom provider can be used without hand-writing model rows.
// discoverResult: bir keşfin sonucu. Skipped, sağlayıcının sohbet ucunu
// desteklemediği için katalogdan dışarıda bırakılan model sayısıdır.
type discoverResult struct {
	Added   int `json:"added"`
	Skipped int `json:"skipped"`
	Total   int `json:"total"`
}

// discoverHint, keşif hatasına yapılacak işi söyleyen kısa bir açıklama ekler.
func discoverHint(err error) string {
	m := err.Error()
	switch {
	case strings.Contains(m, "plain http is only allowed") || strings.Contains(m, "no allowed address") || strings.Contains(m, "blocked address"):
		return m + " — yerel/özel ağ adresi için sağlayıcıda \"Özel ağa izin ver\" açık olmalı"
	case strings.Contains(m, "HTTP 401") || strings.Contains(m, "HTTP 403"):
		return m + " — API anahtarı eksik veya geçersiz"
	case strings.Contains(m, "HTTP 404"):
		return m + " — bu adres /models listesi sunmuyor olabilir; modelleri elle ekleyin"
	case strings.Contains(m, "has no API key"):
		return m
	}
	return m
}

func (s *Server) discoverModels(ctx context.Context, p config.Provider) (discoverResult, error) {
	var res discoverResult
	discovered, err := s.App.Registry.DiscoverModels(ctx, p.ID)
	if err != nil {
		return res, err
	}
	res.Total = len(discovered)
	wantEndpoint := "/chat/completions"
	if p.OpenAIBaseURL == "" && p.AnthropicBaseURL != "" {
		wantEndpoint = "/messages"
	}
	source := p.SourceURL
	if source == "" {
		source = p.BaseURL
	}
	added := 0
	err = s.App.Update(func(c *config.Config) error {
		known := map[string]bool{}
		for _, m := range c.Models {
			if m.ProviderID == p.ID {
				known[m.UpstreamID] = true
			}
		}
		for _, dm := range discovered {
			name := dm.Name
			if name == "" {
				name = dm.ID
			}
			if known[dm.ID] {
				// Zaten katalogda: görünen adı sağlayıcıdan gelenle eşitle
				// (etiketleme bu addan türetiliyor).
				for i := range c.Models {
					if c.Models[i].ProviderID == p.ID && c.Models[i].UpstreamID == dm.ID {
						c.Models[i].DisplayName = name
					}
				}
				continue
			}
			if len(dm.Endpoints) > 0 && !containsStr(dm.Endpoints, wantEndpoint) {
				res.Skipped++
				continue // bu model istenen API biçimini desteklemiyor
			}
			ctxWindow := dm.Context
			if ctxWindow <= 0 {
				ctxWindow = 32_768
			}
			maxOut := int64(8_192)
			if ctxWindow < maxOut {
				maxOut = ctxWindow
			}
			quality, speed := config.ClassifyModel(dm.ID + " " + name)
			caps := []string{core.CapText}
			if p.Kind == "custom" || p.Kind == "openai" || p.Kind == "google" ||
				p.Kind == "dashscope" || p.Kind == "openrouter" {
				caps = append(caps, core.CapTools, core.CapThinking, core.CapCaching)
			}
			c.Models = append(c.Models, core.Model{
				ID: c.UniqueModelID(p.ID, dm.ID), ProviderID: p.ID, UpstreamID: dm.ID,
				DisplayName: name, ContextWindow: ctxWindow, MaxOutput: maxOut,
				Capabilities: caps, Quality: quality, Speed: speed,
				Enabled: true, SourceURL: source, VerifiedAt: config.VerifiedAt,
				Price: core.Price{}, Notes: "Discovered from " + p.Name + " /v1/models.",
			})
			added++
		}
		return nil
	})
	res.Added = added
	return res, err
}

// discoverProviderModels, sağlayıcının /v1/models listesini katalogua aktarır.
func (s *Server) discoverProviderModels(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	id := r.PathValue("id")
	cfg := s.App.Config()
	p, ok := cfg.Provider(id)
	if !ok {
		WriteJSON(w, 404, map[string]any{"error": "provider not found"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	res, err := s.discoverModels(ctx, p)
	if err != nil {
		WriteJSON(w, 502, map[string]any{"error": discoverHint(err)})
		return
	}
	s.App.Store.Audit("admin", "provider_discover", "provider="+id)
	WriteJSON(w, 200, map[string]any{"ok": true, "added": res.Added, "skipped": res.Skipped, "total": res.Total})
}

// deleteProvider removes a user-added provider, or resets a built-in provider
// to its unconfigured state so it falls back into the "other providers" group.
func (s *Server) deleteProvider(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	id := r.PathValue("id")
	cfg := s.App.Config()
	p, ok := cfg.Provider(id)
	if !ok {
		WriteJSON(w, 404, map[string]any{"error": "provider not found"})
		return
	}
	def, hasDefault := config.Default().Provider(id)
	err := s.App.Update(func(c *config.Config) error {
		if p.Kind == "custom" {
			keptModels := c.Models[:0]
			for _, m := range c.Models {
				if m.ProviderID != id {
					keptModels = append(keptModels, m)
				}
			}
			c.Models = keptModels
			keptProviders := c.Providers[:0]
			for _, x := range c.Providers {
				if x.ID != id {
					keptProviders = append(keptProviders, x)
				}
			}
			c.Providers = keptProviders
			return nil
		}
		for i := range c.Providers {
			q := &c.Providers[i]
			if q.ID != id {
				continue
			}
			q.Enabled = false
			q.EnvVar = ""
			if q.Kind == "lmstudio" {
				q.BaseURL = ""
				q.OpenAIBaseURL = ""
				q.AnthropicBaseURL = ""
				kept := c.Models[:0]
				for _, m := range c.Models {
					if m.ProviderID != id {
						kept = append(kept, m)
					}
				}
				c.Models = kept
			} else if hasDefault {
				q.Enabled = def.Enabled
				q.BaseURL = def.BaseURL
				q.OpenAIBaseURL = def.OpenAIBaseURL
				q.AnthropicBaseURL = def.AnthropicBaseURL
				q.Servers = def.Servers
				q.ExtraHeaders = def.ExtraHeaders
			}
			break
		}
		return nil
	})
	if err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	s.App.Registry.DeleteSecret(id)
	s.clearApprovals(id)
	s.App.Store.Audit("admin", "provider_reset", "provider="+id)
	WriteJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) clearApprovals(providerID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	prefix := providerID + "|"
	for k := range s.approvals {
		if strings.HasPrefix(k, prefix) {
			delete(s.approvals, k)
		}
	}
}

func (s *Server) getModels(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	cfg := s.App.Config()
	now := time.Now()
	type mv struct {
		core.Model
		Stale bool `json:"stale"`
	}
	var out []mv
	for _, m := range cfg.Models {
		out = append(out, mv{Model: m, Stale: m.StaleAt(now, 30*24*time.Hour)})
	}
	WriteJSON(w, 200, map[string]any{"models": out})
}

func (s *Server) putModels(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var body struct {
		Models []core.Model `json:"models"`
	}
	if err := decode(r, &body); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	err := s.App.Update(func(c *config.Config) error {
		c.Models = body.Models
		return nil
	})
	if err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	s.App.Store.Audit("admin", "models_update", "")
	WriteJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) getRouting(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	cfg := s.App.Config()
	type modelRef struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Quality  string `json:"quality"`
		Provider string `json:"provider"`
	}
	var refs []modelRef
	for _, m := range cfg.Models {
		refs = append(refs, modelRef{ID: m.ID, Name: m.DisplayName, Quality: m.Quality, Provider: m.ProviderID})
	}
	WriteJSON(w, 200, map[string]any{"routing": cfg.Routing, "models": refs, "tasks": core.Tasks, "tiers": core.Tiers})
}

func validRouting(rt config.Routing) error {
	seen := map[string]bool{}
	for _, r := range rt.Rules {
		if core.TierRank(r.Tier) < 0 {
			return fmt.Errorf("invalid tier %q", r.Tier)
		}
		if !containsStr(core.Tasks, r.Task) {
			return fmt.Errorf("invalid task %q", r.Task)
		}
		k := r.Task + "/" + r.Tier
		if seen[k] {
			return fmt.Errorf("duplicate route %s", k)
		}
		seen[k] = true
	}
	for _, t := range core.Tasks {
		for _, tier := range core.Tiers {
			if !seen[t+"/"+tier] {
				return fmt.Errorf("missing route %s/%s", t, tier)
			}
		}
	}
	names := map[string]bool{}
	for _, r := range rt.Routes {
		if !config.ValidRouteName(r.Name) {
			return fmt.Errorf("yönlendirme adı geçersiz: %q", r.Name)
		}
		if names[r.Name] {
			return fmt.Errorf("yinelenen yönlendirme: %q", r.Name)
		}
		names[r.Name] = true
	}
	return nil
}

func (s *Server) putRouting(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var rt config.Routing
	if err := decode(r, &rt); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	if err := validRouting(rt); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	err := s.App.Update(func(c *config.Config) error {
		c.Routing = rt
		return nil
	})
	if err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	if b, err := json.Marshal(rt); err == nil {
		_ = s.App.Store.SaveRules(string(b), "routing update via UI")
	}
	s.App.Store.Audit("admin", "routing_update", "")
	WriteJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) getBudget(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	cfg := s.App.Config()
	WriteJSON(w, 200, map[string]any{"budget": cfg.Budget, "snapshot": s.App.Budget.Snapshot(budgetLimits(cfg))})
}

func (s *Server) putBudget(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var b config.Budget
	if err := decode(r, &b); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	err := s.App.Update(func(c *config.Config) error {
		c.Budget = b
		return nil
	})
	if err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	s.App.Store.Audit("admin", "budget_update", "")
	WriteJSON(w, 200, map[string]any{"ok": true})
}

func containsStr(xs []string, v string) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}
