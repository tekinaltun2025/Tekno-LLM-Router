package admin

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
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
	// HasCacheRead/HasCacheWrite: kaynak bu alanı gerçekten verdi mi. Vermediyse
	// mevcut değer 0 ile ezilmez.
	HasCacheRead  bool
	HasCacheWrite bool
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
		// Eşleme sağlayıcı türü/kimliği/adres sunucusuyla yapılır; ad ya da not
		// metnindeki bir geçişe (örn. "openrouter" yazan başka sağlayıcı) bakılmaz.
		host := ""
		if u, err := url.Parse(p.BaseURL); err == nil {
			host = strings.ToLower(u.Hostname())
		}
		switch {
		case strings.Contains(strings.ToLower(p.ID), "commandcode") || host == "api.commandcode.ai":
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
		case p.Kind == "openrouter" || strings.ToLower(p.ID) == "openrouter" || host == "openrouter.ai":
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
	err := s.App.Update(func(c *config.Config) error {
		updated = 0
		for i := range c.Models {
			m := &c.Models[i]
			pr, ok := updates[m.ID]
			if !ok {
				continue
			}
			m.Price.InputPerMTok = pr.In
			m.Price.OutputPerMTok = pr.Out
			if pr.HasCacheRead {
				m.Price.CacheReadPerMTok = pr.CacheRead
			}
			if pr.HasCacheWrite && pr.CacheWrite > 0 {
				m.Price.CacheWritePerMTok = pr.CacheWrite
			}
			m.SourceURL = sources[m.ID]
			m.VerifiedAt = time.Now().UTC().Format("2006-01-02")
			updated++
		}
		return nil
	})
	if err != nil {
		// Kaydedilemedi: güncellendi sayılmaz.
		errs = append(errs, "fiyatlar kaydedilemedi: "+err.Error())
		s.App.Store.Audit("admin", "pricing_research", "failed: "+err.Error())
		WriteJSON(w, 500, map[string]any{"updated": 0, "skipped": skipped, "errors": errs, "error": err.Error()})
		return
	}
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
		in, err1 := strconv.ParseFloat(string(m[3]), 64)
		op, err2 := strconv.ParseFloat(string(m[4]), 64)
		cr, err3 := strconv.ParseFloat(string(m[5]), 64)
		if err1 != nil || err2 != nil || in < 0 || op < 0 {
			continue // okunamayan ya da negatif fiyat: yanlış yazmaktansa atla
		}
		pr := modelPrice{In: in, Out: op}
		if err3 == nil && cr >= 0 {
			pr.CacheRead, pr.HasCacheRead = cr, true
		}
		if len(m[6]) > 0 {
			if cw, err := strconv.ParseFloat(string(m[6]), 64); err == nil && cw >= 0 {
				pr.CacheWrite, pr.HasCacheWrite = cw, true
			}
		}
		out = append(out, namedPrice{ID: string(m[1]), Name: string(m[2]), modelPrice: pr})
	}
	return out, nil
}

func fetchOpenRouterPrices(client *http.Client, url string) (map[string]modelPrice, error) {
	b, err := fetchBody(client, url)
	if err != nil {
		return nil, err
	}
	return parseOpenRouterPrices(b)
}

// parseOpenRouterPrices, OpenRouter model listesini fiyat tablosuna çevirir.
// Giriş/çıkış fiyatı boş, okunamayan ya da negatif ("-1" = dinamik fiyat) olan
// model atlanır; önbellek alanı boşsa o alan "verilmedi" sayılır.
func parseOpenRouterPrices(b []byte) (map[string]modelPrice, error) {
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
	// per: "token başına USD" metnini 1M token fiyatına çevirir; geçersizse ok=false.
	per := func(s string) (float64, bool) {
		s = strings.TrimSpace(s)
		if s == "" {
			return 0, false
		}
		v, err := strconv.ParseFloat(s, 64)
		if err != nil || v < 0 {
			return 0, false
		}
		return v * 1_000_000, true
	}
	out := map[string]modelPrice{}
	for _, d := range body.Data {
		in, ok1 := per(d.Pricing.Prompt)
		op, ok2 := per(d.Pricing.Completion)
		if !ok1 || !ok2 {
			continue
		}
		pr := modelPrice{In: in, Out: op}
		pr.CacheRead, pr.HasCacheRead = per(d.Pricing.InputCacheRead)
		pr.CacheWrite, pr.HasCacheWrite = per(d.Pricing.InputCacheWrite)
		out[d.ID] = pr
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
