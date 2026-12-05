package admin

import (
	"net/http"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/store"
)

func (s *Server) getLimits(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	cfg := s.App.Config()
	limitsRows, _ := s.App.Store.ListProviderLimits()
	apiLimits := map[string]store.ProviderLimit{}
	for _, l := range limitsRows {
		apiLimits[l.ProviderID] = l
	}
	type providerRow struct {
		Provider    config.Provider      `json:"provider"`
		Usage       interface{}          `json:"usage"`
		APIReported *store.ProviderLimit `json:"api_reported,omitempty"`
	}
	var providers []providerRow
	for _, p := range cfg.Providers {
		var rep *store.ProviderLimit
		if v, ok := apiLimits[p.ID]; ok {
			vv := v
			rep = &vv
		}
		providers = append(providers, providerRow{Provider: p, Usage: s.App.Limits.ProviderUsage(p.ID), APIReported: rep})
	}
	people, _ := s.App.Store.ListPeople()
	type personRow struct {
		Person store.Person `json:"person"`
		Usage  interface{}  `json:"usage"`
	}
	var persons []personRow
	for _, p := range people {
		persons = append(persons, personRow{Person: p, Usage: s.App.Limits.PersonUsage(p.ID)})
	}
	WriteJSON(w, 200, map[string]any{"providers": providers, "people": persons,
		"note":        "Claude Pro/Max abonelik kotası resmî API'de yayınlanmaz. Bu ekran yalnız API anahtarının döndürdüğü rate-limit başlıklarını ve sizin girdiğiniz limitleri gösterir.",
		"claude_note": "Anthropic API rate-limit başlıkları API anahtarı için geçerlidir; abonelik planı limitleri değildir."})
}

func (s *Server) putLimits(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var body struct {
		Providers []struct {
			ID                string `json:"id"`
			RateLimitRPM      int    `json:"rate_limit_rpm"`
			RateLimitRPD      int    `json:"rate_limit_rpd"`
			RateLimitTPM      int    `json:"rate_limit_tpm"`
			RateLimitTPD      int    `json:"rate_limit_tpd"`
			MonthlyTokenQuota int64  `json:"monthly_token_quota"`
			MaxConcurrency    int    `json:"max_concurrency"`
		} `json:"providers"`
		People []struct {
			ID              string `json:"id"`
			DailyRequests   int64  `json:"daily_requests"`
			MonthlyRequests int64  `json:"monthly_requests"`
			DailyTokens     int64  `json:"daily_tokens"`
			MonthlyTokens   int64  `json:"monthly_tokens"`
		} `json:"people"`
	}
	if err := decode(r, &body); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	for _, p := range body.Providers {
		if p.RateLimitRPM < 0 || p.RateLimitRPD < 0 || p.RateLimitTPM < 0 || p.RateLimitTPD < 0 || p.MonthlyTokenQuota < 0 || p.MaxConcurrency < 0 {
			WriteJSON(w, 400, map[string]any{"error": "limits must not be negative"})
			return
		}
	}
	for _, p := range body.People {
		if p.DailyRequests < 0 || p.MonthlyRequests < 0 || p.DailyTokens < 0 || p.MonthlyTokens < 0 {
			WriteJSON(w, 400, map[string]any{"error": "person limits must not be negative"})
			return
		}
	}
	err := s.App.Update(func(c *config.Config) error {
		byID := map[string]int{}
		for i := range c.Providers {
			byID[c.Providers[i].ID] = i
		}
		for _, p := range body.Providers {
			i, ok := byID[p.ID]
			if !ok {
				continue
			}
			c.Providers[i].RateLimitRPM = p.RateLimitRPM
			c.Providers[i].RateLimitRPD = p.RateLimitRPD
			c.Providers[i].RateLimitTPM = p.RateLimitTPM
			c.Providers[i].RateLimitTPD = p.RateLimitTPD
			c.Providers[i].MonthlyTokenQuota = p.MonthlyTokenQuota
			c.Providers[i].MaxConcurrency = p.MaxConcurrency
		}
		return nil
	})
	if err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	for _, p := range body.People {
		person, ok, err := s.App.Store.PersonByID(p.ID)
		if err != nil || !ok {
			continue
		}
		person.DailyRequests = p.DailyRequests
		person.MonthlyRequests = p.MonthlyRequests
		person.DailyTokens = p.DailyTokens
		person.MonthlyTokens = p.MonthlyTokens
		if err := s.App.Store.UpdatePerson(person); err != nil {
			WriteJSON(w, 500, map[string]any{"error": err.Error()})
			return
		}
	}
	s.App.Store.Audit("admin", "limits_update", "")
	WriteJSON(w, 200, map[string]any{"ok": true})
}
