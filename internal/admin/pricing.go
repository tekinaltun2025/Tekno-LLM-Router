package admin

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
)

type modelPrice struct {
	In         float64
	Out        float64
	CacheRead  float64
	CacheWrite float64
}

type namedPrice struct {
	modelPrice
	ID   string
	Name string
}

// researchPricing, resmî fiyat kaynaklarından model maliyetlerini çeker.
// Şu an JSON/HTML'i güvenilir olan iki kaynak desteklenir:
//   - OpenRouter: /api/v1/models (token başına fiyat)
//   - Command Code: pricing-limits sayfasındaki gömülü model tablosu
//
// Diğer sağlayıcılar atlanır; yanlış fiyat yazmaktansa hiç yazmamak esastır.
func (s *Server) researchPricing(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	cfg := s.App.Config()
	client := &http.Client{Timeout: 25 * time.Second}
	updates := map[string]modelPrice{}
	sources := map[string]string{}
	var errs []string
	skipped := 0

	for _, p := range cfg.Providers {
		if !p.Enabled {
			continue
		}
		hay := strings.ToLower(p.ID + " " + p.Name + " " + p.BaseURL + " " + p.SourceURL)
		switch {
		case strings.Contains(hay, "commandcode"):
			src := "https://commandcode.ai/docs/resources/pricing-limits"
			prices, err := fetchCommandCodePrices(client, src)
			if err != nil {
				errs = append(errs, "Command Code: "+err.Error())
				continue
			}
			for _, m := range cfg.Models {
				if m.ProviderID != p.ID || !m.Enabled {
					continue
				}
				if pr, ok := matchNamedPrice(prices, m); ok {
					updates[m.ID] = pr
					sources[m.ID] = src
				}
			}
		case strings.Contains(hay, "openrouter"):
			src := "https://openrouter.ai/api/v1/models"
			prices, err := fetchOpenRouterPrices(client, src)
			if err != nil {
				errs = append(errs, "OpenRouter: "+err.Error())
				continue
			}
			for _, m := range cfg.Models {
				if m.ProviderID != p.ID || !m.Enabled {
					continue
				}
				if pr, ok := prices[m.UpstreamID]; ok {
					updates[m.ID] = pr
					sources[m.ID] = src
				}
			}
		default:
			skipped++
		}
	}

	updated := 0
	_ = s.App.Update(func(c *config.Config) error {
		for i := range c.Models {
			m := &c.Models[i]
			pr, ok := updates[m.ID]
			if !ok {
				continue
			}
			m.Price.InputPerMTok = pr.In
			m.Price.OutputPerMTok = pr.Out
			m.Price.CacheReadPerMTok = pr.CacheRead
			if pr.CacheWrite > 0 {
				m.Price.CacheWritePerMTok = pr.CacheWrite
			}
			m.SourceURL = sources[m.ID]
			m.VerifiedAt = time.Now().UTC().Format("2006-01-02")
			updated++
		}
		return nil
	})
	s.App.Store.Audit("admin", "pricing_research", fmt.Sprintf("updated=%d", updated))
	WriteJSON(w, 200, map[string]any{
		"updated": updated,
		"skipped": skipped,
		"errors":  errs,
	})
}

func fetchBody(client *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "llm-router/price-research")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

var ccPriceRe = regexp.MustCompile(`\\"id\\":\\"([^"\\]+)\\",\\"name\\":\\"([^"\\]+)\\".{0,300}?\\"inputCost\\":([0-9.]+),\\"outputCost\\":([0-9.]+),\\"cacheReadCost\\":([0-9.]+)(?:,\\"cacheWriteCost\\":([0-9.]+))?`)

func fetchCommandCodePrices(client *http.Client, url string) ([]namedPrice, error) {
	b, err := fetchBody(client, url)
	if err != nil {
		return nil, err
	}
	matches := ccPriceRe.FindAllSubmatch(b, -1)
	if len(matches) == 0 {
		return nil, fmt.Errorf("fiyat tablosu bulunamadı")
	}
	out := make([]namedPrice, 0, len(matches))
	for _, m := range matches {
		in, _ := strconv.ParseFloat(string(m[3]), 64)
		op, _ := strconv.ParseFloat(string(m[4]), 64)
		cr, _ := strconv.ParseFloat(string(m[5]), 64)
		cw := 0.0
		if len(m[6]) > 0 {
			cw, _ = strconv.ParseFloat(string(m[6]), 64)
		}
		out = append(out, namedPrice{
			ID:   string(m[1]),
			Name: string(m[2]),
			modelPrice: modelPrice{
				In: in, Out: op, CacheRead: cr, CacheWrite: cw,
			},
		})
	}
	return out, nil
}

func fetchOpenRouterPrices(client *http.Client, url string) (map[string]modelPrice, error) {
	b, err := fetchBody(client, url)
	if err != nil {
		return nil, err
	}
	var body struct {
		Data []struct {
			ID      string `json:"id"`
			Pricing struct {
				Prompt          string `json:"prompt"`
				Completion      string `json:"completion"`
				InputCacheRead  string `json:"input_cache_read"`
				InputCacheWrite string `json:"input_cache_write"`
			} `json:"pricing"`
		} `json:"data"`
	}
	if err := json.Unmarshal(b, &body); err != nil {
		return nil, err
	}
	out := map[string]modelPrice{}
	for _, d := range body.Data {
		per := func(s string) float64 {
			v, _ := strconv.ParseFloat(s, 64)
			return v * 1_000_000
		}
		out[d.ID] = modelPrice{
			In: per(d.Pricing.Prompt), Out: per(d.Pricing.Completion),
			CacheRead: per(d.Pricing.InputCacheRead), CacheWrite: per(d.Pricing.InputCacheWrite),
		}
	}
	return out, nil
}

func matchNamedPrice(prices []namedPrice, m core.Model) (modelPrice, bool) {
	wantName := normalizePriceName(m.DisplayName)
	wantSlug := upstreamSlug(m.UpstreamID)
	for _, p := range prices {
		if p.ID == wantSlug || normalizePriceName(p.Name) == wantName {
			return p.modelPrice, true
		}
	}
	// "(latest)" gibi ekler iki tarafta da temizlendiği için isim eşleşmesi yeterli.
	return modelPrice{}, false
}

func normalizePriceName(s string) string {
	s = strings.ToLower(s)
	if i := strings.Index(s, "("); i > 0 {
		s = s[:i]
	}
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func upstreamSlug(id string) string {
	if i := strings.LastIndex(id, "/"); i >= 0 {
		id = id[i+1:]
	}
	return strings.ToLower(id)
}
