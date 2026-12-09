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
	// Alanlar işaretçidir: gövdede olmayan sınır mevcut değerde kalır.
	var body struct {
		Providers []struct {
			ID                string `json:"id"`
			RateLimitRPM      *int   `json:"rate_limit_rpm"`
			RateLimitRPD      *int   `json:"rate_limit_rpd"`
			RateLimitTPM      *int   `json:"rate_limit_tpm"`
			RateLimitTPD      *int   `json:"rate_limit_tpd"`
			MonthlyTokenQuota *int64 `json:"monthly_token_quota"`
			MaxConcurrency    *int   `json:"max_concurrency"`
		} `json:"providers"`
		People []struct {
			ID              string `json:"id"`
			DailyRequests   *int64 `json:"daily_requests"`
			MonthlyRequests *int64 `json:"monthly_requests"`
			DailyTokens     *int64 `json:"daily_tokens"`
			MonthlyTokens   *int64 `json:"monthly_tokens"`
		} `json:"people"`
	}
	if err := decode(r, &body); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	neg := func(v ...*int) bool {
		for _, x := range v {
			if x != nil && *x < 0 {
				return true
			}
		}
		return false
	}
	neg64 := func(v ...*int64) bool {
		for _, x := range v {
			if x != nil && *x < 0 {
				return true
			}
		}
		return false
	}
	before := s.App.Config()
	haveProv := map[string]bool{}
	for _, p := range before.Providers {
		haveProv[p.ID] = true
	}
	for _, p := range body.Providers {
		if neg(p.RateLimitRPM, p.RateLimitRPD, p.RateLimitTPM, p.RateLimitTPD, p.MaxConcurrency) || neg64(p.MonthlyTokenQuota) {
			WriteJSON(w, 400, map[string]any{"error": "limits must not be negative"})
			return
		}
		if !haveProv[p.ID] {
			WriteJSON(w, 404, map[string]any{"error": "provider not found: " + p.ID})
			return
		}
	}
	// Kişi sınırları: kişiler baştan doğrulanır, yalnız sınır sütunları yazılır.
	var limits []store.PersonLimits
	for _, p := range body.People {
		if neg64(p.DailyRequests, p.MonthlyRequests, p.DailyTokens, p.MonthlyTokens) {
			WriteJSON(w, 400, map[string]any{"error": "person limits must not be negative"})
			return
		}
		person, ok, err := s.App.Store.PersonByID(p.ID)
		if err != nil {
			WriteJSON(w, 500, map[string]any{"error": err.Error()})
			return
		}
		if !ok || person.Deleted {
			WriteJSON(w, 404, map[string]any{"error": "person not found: " + p.ID})
			return
		}
		l := store.PersonLimits{ID: p.ID, DailyRequests: person.DailyRequests, MonthlyRequests: person.MonthlyRequests,
			DailyTokens: person.DailyTokens, MonthlyTokens: person.MonthlyTokens}
		if p.DailyRequests != nil {
			l.DailyRequests = *p.DailyRequests
		}
		if p.MonthlyRequests != nil {
			l.MonthlyRequests = *p.MonthlyRequests
		}
		if p.DailyTokens != nil {
			l.DailyTokens = *p.DailyTokens
		}
		if p.MonthlyTokens != nil {
			l.MonthlyTokens = *p.MonthlyTokens
		}
		limits = append(limits, l)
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
			q := &c.Providers[i]
			if p.RateLimitRPM != nil {
				q.RateLimitRPM = *p.RateLimitRPM
			}
			if p.RateLimitRPD != nil {
				q.RateLimitRPD = *p.RateLimitRPD
			}
			if p.RateLimitTPM != nil {
				q.RateLimitTPM = *p.RateLimitTPM
			}
			if p.RateLimitTPD != nil {
				q.RateLimitTPD = *p.RateLimitTPD
			}
			if p.MonthlyTokenQuota != nil {
				q.MonthlyTokenQuota = *p.MonthlyTokenQuota
			}
			if p.MaxConcurrency != nil {
				q.MaxConcurrency = *p.MaxConcurrency
			}
		}
		return nil
	})
	if err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	if len(limits) > 0 {
		if err := s.App.Store.UpdatePeopleLimits(limits); err != nil {
			// Yarım kalmasın: sağlayıcı sınırlarını eski hâline döndür.
			if rb := s.App.Update(func(c *config.Config) error {
				old := map[string]config.Provider{}
				for _, p := range before.Providers {
					old[p.ID] = p
				}
				touched := map[string]bool{}
				for _, p := range body.Providers {
					touched[p.ID] = true
				}
				for i := range c.Providers {
					if o, ok := old[c.Providers[i].ID]; ok && touched[o.ID] {
						c.Providers[i].RateLimitRPM, c.Providers[i].RateLimitRPD = o.RateLimitRPM, o.RateLimitRPD
						c.Providers[i].RateLimitTPM, c.Providers[i].RateLimitTPD = o.RateLimitTPM, o.RateLimitTPD
						c.Providers[i].MonthlyTokenQuota, c.Providers[i].MaxConcurrency = o.MonthlyTokenQuota, o.MaxConcurrency
					}
				}
				return nil
			}); rb != nil {
				WriteJSON(w, 500, map[string]any{"error": err.Error() + " (provider limits could not be rolled back: " + rb.Error() + ")"})
				return
			}
			WriteJSON(w, 500, map[string]any{"error": err.Error()})
			return
		}
	}
	s.App.Store.Audit("admin", "limits_update", "")
	WriteJSON(w, 200, map[string]any{"ok": true})
}
