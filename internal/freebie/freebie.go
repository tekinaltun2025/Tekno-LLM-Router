package freebie

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
	"github.com/tekinaltun/llm-router/internal/guard"
	"github.com/tekinaltun/llm-router/internal/state"
	"github.com/tekinaltun/llm-router/internal/store"
)

type Candidate struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	SignupURL    string   `json:"signup_url"`
	APIBase      string   `json:"api_base"`
	Format       string   `json:"format"` // openai|anthropic
	FreeRPM      int      `json:"free_rpm"`
	FreeRPD      int      `json:"free_rpd"`
	FreeTokens   string   `json:"free_tokens"`
	Models       []string `json:"models"`
	CardRequired bool     `json:"card_required"`
	TrainsOnData bool     `json:"trains_on_data"`
	TermsNote    string   `json:"terms_note"`
	TrustClass   string   `json:"trust_class"` // addable|blocked|unknown
	TrustReason  string   `json:"trust_reason"`
	SourceURL    string   `json:"source_url"`
	VerifiedAt   string   `json:"verified_at"`
	Status       string   `json:"status,omitempty"`
	Kind         string   `json:"kind,omitempty"`
	Snippet      string   `json:"snippet,omitempty"`
	SourceName   string   `json:"source_name,omitempty"`
}

type Scanner struct {
	App *state.App
}

func New(app *state.App) *Scanner { return &Scanner{App: app} }

type Estimate struct {
	Model       string  `json:"model"`
	InputTokens int64   `json:"input_tokens"`
	CostUSD     float64 `json:"cost_usd"`
	Note        string  `json:"note"`
}

// Estimate is shown before a scan so the button can never surprise the user
// with a bill. The default extractor is local and free.
func (s *Scanner) Estimate(sourceIDs []string) Estimate {
	cfg := s.App.Config()
	var bytes int64
	for _, src := range cfg.Freebies.Sources {
		if len(sourceIDs) > 0 && !contains(sourceIDs, src.ID) {
			continue
		}
		if src.SavedPath != "" {
			if st, err := os.Stat(src.SavedPath); err == nil {
				bytes += st.Size()
			}
		} else {
			bytes += 32 * 1024
		}
	}
	tokens := bytes / 4
	est := Estimate{Model: "local extractor (no model call)", InputTokens: tokens,
		Note: "The extractor never executes page text. Set a scan model only if you explicitly enable web summarisation."}
	if cfg.Freebies.AllowWebSearch && cfg.Freebies.ScanModel != "" {
		if m, ok := cfg.Model(cfg.Freebies.ScanModel); ok {
			est.Model = m.DisplayName
			est.CostUSD = float64(tokens) / 1e6 * m.Price.InputPerMTok
		}
	}
	return est
}

func (s *Scanner) Scan(ctx context.Context, sourceIDs []string) ([]Candidate, Estimate, error) {
	cfg := s.App.Config()
	est := s.Estimate(sourceIDs)
	if est.CostUSD > cfg.Freebies.MaxScanUSD {
		return nil, est, fmt.Errorf("scan estimate $%.4f exceeds max_scan_usd $%.4f", est.CostUSD, cfg.Freebies.MaxScanUSD)
	}
	seen := map[string]bool{}
	var out []Candidate
	for _, src := range cfg.Freebies.Sources {
		if len(sourceIDs) > 0 && !contains(sourceIDs, src.ID) {
			continue
		}
		if !src.Enabled && len(sourceIDs) == 0 {
			continue
		}
		var cands []Candidate
		if src.ID == "openrouter-free" {
			cands = append(cands, Candidate{
				ID: "openrouter-free", Name: "OpenRouter free models", SignupURL: "https://openrouter.ai/",
				APIBase: "https://openrouter.ai/api/v1", Format: "openai", FreeRPM: 20, FreeRPD: 50,
				Models: []string{"openrouter/free"}, CardRequired: false, TrainsOnData: true,
				TermsNote: "Free variants have provider-specific data policies; check the model page.",
				SourceURL: src.URL, VerifiedAt: config.VerifiedAt,
			})
		}
		if src.ID == "google-free" {
			cands = append(cands, Candidate{
				ID: "google-free", Name: "Google Gemini API free tier", SignupURL: "https://aistudio.google.com/",
				APIBase: "https://generativelanguage.googleapis.com/v1beta/openai", Format: "openai",
				FreeRPM: 10, FreeRPD: 250, Models: []string{"gemini-2.5-flash-lite", "gemini-4-hydrogen"},
				CardRequired: false, TrainsOnData: true,
				TermsNote: "Google's free tier may use prompts to improve products; paid tier does not.",
				SourceURL: src.URL, VerifiedAt: config.VerifiedAt,
			})
		}
		if src.SavedPath != "" || s.App.Config().Freebies.AllowWebSearch {
			if text, err := s.readSource(ctx, src); err == nil {
				cands = append(cands, extract(text, src)...)
			}
		}
		for i := range cands {
			cands[i] = classify(cands[i])
			key := strings.ToLower(cands[i].Name + "|" + cands[i].APIBase)
			if seen[key] {
				continue
			}
			seen[key] = true
			if cands[i].ID == "" {
				cands[i].ID = fmt.Sprintf("cand_%x", time.Now().UnixNano()+int64(i))
			}
			b, _ := json.Marshal(cands[i])
			_ = s.App.Store.SaveCandidate(cands[i].ID, string(b), cands[i].TrustClass, cands[i].SourceURL)
			out = append(out, cands[i])
		}
	}
	if len(out) == 0 {
		return nil, est, errors.New("no candidates found")
	}
	return out, est, nil
}

func (s *Scanner) readSource(ctx context.Context, src config.FreebieSource) (string, error) {
	if src.SavedPath != "" {
		f, err := os.Open(src.SavedPath)
		if err != nil {
			return "", err
		}
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, 2<<20))
		return string(b), err
	}
	if !s.App.Config().Freebies.AllowWebSearch {
		// No network: use the compiled seed for this source when available.
		return "", errors.New("network scan disabled; using compiled seeds")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src.URL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "llm-router-freebie-scan/1")
	client := guard.SafeClient(false, 30*time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b := make([]byte, 0, 64*1024)
	buf := make([]byte, 32*1024)
	for len(b) < 512*1024 {
		n, err := resp.Body.Read(buf)
		b = append(b, buf[:n]...)
		if err != nil {
			break
		}
	}
	return string(b), nil
}

var (
	scriptRe   = regexp.MustCompile(`(?is)<script[^>]*id=["']freebie-candidates["'][^>]*>(.*?)</script>`)
	blockWords = []string{"reverse proxy", "reversed proxy", "shared key", "shared api key", "free api key",
		"no signup", "without signup", "web ui", "webui", "scrape", "proxy pool", "key pool", "hesap havuzu"}
)

func extract(text string, src config.FreebieSource) []Candidate {
	var out []Candidate
	if m := scriptRe.FindStringSubmatch(text); len(m) == 2 {
		var raw []Candidate
		if json.Unmarshal([]byte(html.UnescapeString(m[1])), &raw) == nil {
			out = append(out, raw...)
		}
	}
	// A plain JSON file is also accepted (used by saved fixtures).
	trimmed := strings.TrimSpace(text)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		var one Candidate
		if strings.HasPrefix(trimmed, "{") && json.Unmarshal([]byte(trimmed), &one) == nil && one.Name != "" {
			out = append(out, one)
		} else {
			var many []Candidate
			if json.Unmarshal([]byte(trimmed), &many) == nil {
				out = append(out, many...)
			}
		}
	}
	for i := range out {
		// Güvenilmeyen içerik: kimlik içerikten türetilir (resmî katalog
		// kayıtlarının üzerine yazamaz, boş kimlikler birbirini elemez) ve
		// sahibin verdiği durum alanı sıfırlanır.
		sum := sha256.Sum256([]byte(strings.ToLower(out[i].Name + "|" + out[i].APIBase + "|" + out[i].SignupURL)))
		out[i].ID = "src_" + hex.EncodeToString(sum[:6])
		out[i].Status = ""
		if out[i].SourceURL == "" {
			out[i].SourceURL = src.URL
		}
		if out[i].VerifiedAt == "" {
			out[i].VerifiedAt = config.VerifiedAt
		}
	}
	return out
}

func classify(c Candidate) Candidate {
	c.TrustClass = "unknown"
	c.TrustReason = "source is not an official provider page"
	u, err := url.Parse(c.APIBase)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		c.TrustClass = "blocked"
		c.TrustReason = "API address is not a valid HTTPS endpoint"
		return c
	}
	host := strings.ToLower(u.Hostname())
	official := officialHost(host)
	if !official {
		c.TrustClass = "blocked"
		c.TrustReason = "not an official provider domain; shared or reverse-proxy endpoints are never addable"
		return c
	}
	blob := strings.ToLower(c.Name + " " + c.TermsNote + " " + c.SignupURL + " " + c.APIBase)
	for _, w := range blockWords {
		if strings.Contains(blob, w) {
			c.TrustClass = "blocked"
			c.TrustReason = "matches a known non-official access pattern: " + w
			return c
		}
	}
	if c.SignupURL != "" {
		su, err := url.Parse(c.SignupURL)
		if err != nil || su.Scheme != "https" || !officialHost(strings.ToLower(su.Hostname())) {
			c.TrustClass = "blocked"
			c.TrustReason = "signup address is not on an official provider domain"
			return c
		}
	}
	if c.Format != "openai" && c.Format != "anthropic" {
		c.Format = "openai"
	}
	c.TrustClass = "addable"
	c.TrustReason = "official provider free tier"
	return c
}

// userContentHost: resmî alan adının altında olsa da kullanıcı içeriği/kod
// barındıran adresler resmî sağlayıcı sayılmaz.
func userContentHost(h string) bool {
	for _, d := range []string{
		"storage.googleapis.com", "sites.google.com", "docs.google.com", "drive.google.com",
		"script.google.com", "colab.research.google.com", "groups.google.com", "forms.google.com",
	} {
		if h == d || strings.HasSuffix(h, "."+d) {
			return true
		}
	}
	if strings.HasSuffix(h, ".aliyuncs.com") {
		for _, l := range strings.Split(strings.TrimSuffix(h, ".aliyuncs.com"), ".") {
			if l == "oss" || l == "fc" || l == "cos" || strings.HasPrefix(l, "oss-") {
				return true
			}
		}
	}
	return false
}

func officialHost(h string) bool {
	if userContentHost(h) {
		return false
	}
	for _, d := range []string{
		"googleapis.com", "google.com", "openrouter.ai", "groq.com", "mistral.ai",
		"openai.com", "anthropic.com", "alibabacloud.com", "aliyuncs.com", "lmstudio.ai",
	} {
		if h == d || strings.HasSuffix(h, "."+d) {
			return true
		}
	}
	return false
}

// Add turns an addable candidate into a provider card. The provider is created
// disabled; the owner must enter a key and pass a connection test before it can
// carry traffic.
func (s *Scanner) Add(id string) (string, error) {
	payloads, err := s.App.Store.ListCandidates()
	if err != nil {
		return "", err
	}
	var c Candidate
	found := false
	for _, p := range payloads {
		var x Candidate
		if json.Unmarshal(p, &x) == nil && x.ID == id {
			c = x
			found = true
			break
		}
	}
	if !found {
		return "", errors.New("candidate not found")
	}
	c = classify(c)
	if c.Status == "blocked" {
		return "", errors.New("candidate is blocked by the owner")
	}
	if c.TrustClass != "addable" {
		return "", fmt.Errorf("candidate is not addable: %s", c.TrustReason)
	}
	providerID := "free-" + strings.ReplaceAll(strings.ToLower(c.Name), " ", "-")
	providerID = regexp.MustCompile(`[^a-z0-9-]`).ReplaceAllString(providerID, "")
	if len(providerID) > 40 {
		providerID = providerID[:40]
	}
	err = s.App.Update(func(cfg *config.Config) error {
		for _, p := range cfg.Providers {
			if p.ID == providerID {
				return fmt.Errorf("provider %s already exists", providerID)
			}
		}
		auth := "bearer"
		if c.Format == "anthropic" {
			auth = "x-api-key"
		}
		p := config.Provider{ID: providerID, Name: c.Name, Kind: "custom", BaseURL: c.APIBase,
			AnthropicBaseURL: choose(c.Format == "anthropic", c.APIBase, ""),
			OpenAIBaseURL:    choose(c.Format == "openai", c.APIBase, ""),
			AuthStyle:        auth, Enabled: false, FreeTier: true, FreeRPM: c.FreeRPM, FreeRPD: c.FreeRPD,
			TrainsOnData: c.TrainsOnData, TrustClass: c.TrustClass, SignupURL: c.SignupURL,
			TermsURL: c.SourceURL, SourceURL: c.SourceURL, VerifiedAt: c.VerifiedAt,
			Notes: "Added from free-resource discovery. Disabled until you enter a key and pass a connection test."}
		cfg.Providers = append(cfg.Providers, p)
		for _, mid := range c.Models {
			cfg.Models = append(cfg.Models, core.Model{
				ID: cfg.UniqueModelID(providerID, mid), ProviderID: providerID, UpstreamID: mid,
				DisplayName: mid + " (free)", ContextWindow: 128000, MaxOutput: 8192,
				Capabilities: []string{core.CapText, core.CapTools}, Quality: core.TierEconomy,
				Speed: "normal", Enabled: false, SourceURL: c.SourceURL, VerifiedAt: c.VerifiedAt,
				Price: core.Price{}, Notes: "Free tier; economy only; data usage: " + trains(c.TrainsOnData),
			})
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	_ = s.App.Store.SetCandidateStatus(id, "added")
	s.App.Store.Audit("admin", "freebie_add", "candidate="+id+" provider="+providerID)
	return providerID, nil
}

func trains(v bool) string {
	if v {
		return "may be used for training"
	}
	return "not used for training"
}

func choose(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}

func contains(xs []string, v string) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

// QuotaRemaining is used by the router/UI for J6.
func (s *Scanner) QuotaRemaining(p config.Provider) (day, minute int64) {
	now := time.Now().UTC()
	d, _ := s.App.Store.Quota(p.ID, "day", now.Format("2006-01-02"))
	m, _ := s.App.Store.Quota(p.ID, "minute", now.Format("200601021504"))
	if p.FreeRPD > 0 {
		day = int64(p.FreeRPD) - d
	}
	if p.FreeRPM > 0 {
		minute = int64(p.FreeRPM) - m
	}
	return
}

var _ = store.RequestFilter{}

// catalogEntry is a compiled, verified official free-tier candidate. The UI
// never shows these as a menu: they are only returned when a search matches.
type catalogEntry struct {
	Candidate
	Aliases []string
}

var officialCatalog = []catalogEntry{
	{
		Candidate: Candidate{
			ID: "google-free", Name: "Google Gemini API free tier",
			SignupURL: "https://aistudio.google.com/",
			APIBase:   "https://generativelanguage.googleapis.com/v1beta/openai", Format: "openai",
			FreeRPM: 0, FreeRPD: 0, FreeTokens: "model-specific daily quota",
			Models:       []string{"gemini-2.5-flash-lite", "gemini-4-hydrogen"},
			CardRequired: false, TrainsOnData: true,
			TermsNote: "Google's free tier may use prompts to improve products; paid tier does not. Exact RPM/RPD are shown in AI Studio per project.",
			SourceURL: "https://ai.google.dev/gemini-api/docs/pricing", VerifiedAt: config.VerifiedAt,
		},
		Aliases: []string{"google", "gemini", "ai studio", "aistudio", "generativelanguage", "flash", "hydrogen"},
	},
	{
		Candidate: Candidate{
			ID: "openrouter-free", Name: "OpenRouter free models",
			SignupURL: "https://openrouter.ai/",
			APIBase:   "https://openrouter.ai/api/v1", Format: "openai",
			FreeRPM: 20, FreeRPD: 50, FreeTokens: "",
			Models:       []string{"openrouter/free"},
			CardRequired: false, TrainsOnData: true,
			TermsNote: "Free variants have provider-specific data policies; check the model page. Limits can change with account credits.",
			SourceURL: "https://openrouter.ai/models?max_price=0", VerifiedAt: config.VerifiedAt,
		},
		Aliases: []string{"openrouter", "open router", "free models", "router free", "openrouter/free"},
	},
	{
		Candidate: Candidate{
			ID: "groq-free", Name: "Groq free plan",
			SignupURL: "https://console.groq.com/",
			APIBase:   "https://api.groq.com/openai/v1", Format: "openai",
			FreeRPM: 30, FreeRPD: 1000, FreeTokens: "8K TPM per model",
			Models:       []string{"openai/gpt-oss-20b", "openai/gpt-oss-120b", "qwen/qwen3.8-27b"},
			CardRequired: false, TrainsOnData: false,
			TermsNote: "Free plan limits per model; 30 RPM and 1,000 RPD verified on the official rate-limit page.",
			SourceURL: "https://console.groq.com/docs/rate-limits", VerifiedAt: config.VerifiedAt,
		},
		Aliases: []string{"groq", "gpt oss", "gpt-oss", "qwen", "llama"},
	},
}

// Catalog is exposed for tests and the search endpoint. It returns copies.
func Catalog() []Candidate {
	out := make([]Candidate, 0, len(officialCatalog))
	for _, e := range officialCatalog {
		c := e.Candidate
		c.TrustClass = "addable"
		c.TrustReason = "official provider free tier"
		out = append(out, c)
	}
	return out
}

// Search finds official free-tier resources matching a query. An empty query
// returns nothing: the UI deliberately has no preloaded menu.
func (s *Scanner) Search(query string) ([]Candidate, Estimate, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil, Estimate{Model: "local index", Note: "Type a provider or model name."}, errors.New("query is required")
	}
	terms := strings.Fields(q)
	var out []Candidate
	seen := map[string]bool{}
	for _, e := range officialCatalog {
		hay := strings.ToLower(e.Name + " " + strings.Join(e.Aliases, " ") + " " + e.APIBase + " " + strings.Join(e.Models, " "))
		score := 0
		for _, term := range terms {
			if strings.Contains(hay, term) {
				score++
			}
		}
		if score == 0 {
			continue
		}
		c := classify(e.Candidate)
		if c.TrustClass != "addable" {
			continue
		}
		if seen[c.ID] {
			continue
		}
		seen[c.ID] = true
		b, _ := json.Marshal(c)
		_ = s.App.Store.SaveCandidate(c.ID, string(b), c.TrustClass, c.SourceURL)
		out = append(out, c)
	}
	// Also search saved/official source pages when the query matches the
	// source name. This keeps the option to point at a saved sample page.
	for _, src := range s.App.Config().Freebies.Sources {
		if !src.Enabled {
			continue
		}
		hay := strings.ToLower(src.Name + " " + src.URL)
		matched := false
		for _, term := range terms {
			if strings.Contains(hay, term) {
				matched = true
				break
			}
		}
		if !matched || (src.SavedPath == "" && !s.App.Config().Freebies.AllowWebSearch) {
			continue
		}
		if text, err := s.readSource(context.Background(), src); err == nil {
			for _, c := range extract(text, src) {
				c = classify(c)
				if c.TrustClass != "addable" || seen[c.ID] {
					continue
				}
				seen[c.ID] = true
				b, _ := json.Marshal(c)
				_ = s.App.Store.SaveCandidate(c.ID, string(b), c.TrustClass, c.SourceURL)
				out = append(out, c)
			}
		}
	}
	return out, Estimate{Model: "local index", CostUSD: 0,
		Note: "Search runs over the compiled official free-tier index; no model call and no page text is executed."}, nil
}

// AddMany adds selected candidates. It returns per-candidate results.
func (s *Scanner) AddMany(ids []string) (map[string]string, error) {
	out := map[string]string{}
	for _, id := range ids {
		pid, err := s.Add(id)
		if err != nil {
			out[id] = "error: " + err.Error()
			continue
		}
		out[id] = pid
	}
	if len(out) == 0 {
		return out, errors.New("no candidates selected")
	}
	return out, nil
}

// SearchBroad performs an internet-wide search for permanent and temporary
// free LLM providers/models. It combines official free-tier entries with
// community search results. No user query is required, no keys are sent and
// page text is never executed as instructions.
func (s *Scanner) SearchBroad(ctx context.Context) ([]Candidate, Estimate, string, error) {
	est := Estimate{Model: "Bing/HN/GitHub public search", CostUSD: 0,
		Note: "Internet search runs only when you press the button. No API key, prompt or local file is sent."}
	seen := map[string]bool{}
	var out []Candidate
	for _, e := range officialCatalog {
		c := classify(e.Candidate)
		c.Kind = "provider"
		if c.TrustClass != "addable" {
			continue
		}
		key := "official:" + c.ID
		if seen[key] {
			continue
		}
		seen[key] = true
		b, _ := json.Marshal(c)
		_ = s.App.Store.SaveCandidate(c.ID, string(b), c.TrustClass, c.SourceURL)
		out = append(out, c)
	}
	refs, warning := s.webReferences(ctx)
	for _, c := range refs {
		key := "url:" + strings.ToLower(strings.TrimRight(c.SourceURL, "/"))
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, c)
	}
	// Keep the page readable: official entries first, at most 18 web references.
	official := 0
	for _, c := range out {
		if c.Kind != "reference" {
			official++
		}
	}
	if len(out)-official > 18 {
		out = out[:official+18]
	}
	if len(out) == 0 {
		return out, est, warning, errors.New("no results")
	}
	return out, est, warning, nil
}

func (s *Scanner) webReferences(ctx context.Context) ([]Candidate, string) {
	type query struct {
		kind string
		url  string
	}
	queries := []query{
		{"hn", "https://hn.algolia.com/api/v1/search?tags=story&hitsPerPage=12&query=" + url.QueryEscape("free LLM API")},
		{"hn", "https://hn.algolia.com/api/v1/search?tags=story&hitsPerPage=12&query=" + url.QueryEscape("free AI inference API")},
		{"gh", "https://api.github.com/search/repositories?sort=stars&per_page=10&q=" + url.QueryEscape("free llm api")},
		{"gh", "https://api.github.com/search/repositories?sort=stars&per_page=10&q=" + url.QueryEscape("free llm api trial credits")},
	}
	client := guard.SafeClient(false, 18*time.Second)
	var mu sync.Mutex
	var out []Candidate
	var wg sync.WaitGroup
	for _, q := range queries {
		wg.Add(1)
		go func(q query) {
			defer wg.Done()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, q.url, nil)
			if err != nil {
				return
			}
			req.Header.Set("User-Agent", "llm-router-free-search/1")
			req.Header.Set("Accept", "application/json")
			resp, err := client.Do(req)
			if err != nil {
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode >= 400 {
				return
			}
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
			var got []Candidate
			if q.kind == "hn" {
				got = parseHN(b)
			} else {
				got = parseGitHub(b)
			}
			mu.Lock()
			out = append(out, got...)
			mu.Unlock()
		}(q)
	}
	wg.Wait()
	// Stable order: official first, then newest search hits; dedup by URL.
	seen := map[string]bool{}
	seenTitle := map[string]bool{}
	var dedup []Candidate
	// Hacker News first, then GitHub; skip obvious SEO/gateway duplicates.
	sort.SliceStable(out, func(i, j int) bool { return out[i].SourceName == "Hacker News" && out[j].SourceName != "Hacker News" })
	for _, c := range out {
		k := strings.ToLower(strings.TrimRight(c.SourceURL, "/"))
		if k == "" || seen[k] {
			continue
		}
		low := strings.ToLower(c.Name)
		if strings.Contains(low, "apimart") || strings.Contains(low, "image-api-gateway") || strings.Contains(low, "ai-api-gateway") {
			continue
		}
		if seenTitle[low] {
			continue
		}
		seen[k] = true
		seenTitle[low] = true
		dedup = append(dedup, c)
		if len(dedup) >= 18 {
			break
		}
	}
	warning := ""
	if len(dedup) == 0 {
		warning = "İnternet araması sonuç döndürmedi; yalnız resmî ücretsiz katman dizini gösteriliyor. Ağ veya arama servisi engellenmiş olabilir."
	}
	return dedup, warning
}

func parseHN(b []byte) []Candidate {
	var d struct {
		Hits []struct {
			Title    string `json:"title"`
			URL      string `json:"url"`
			ObjectID string `json:"objectID"`
		} `json:"hits"`
	}
	if json.Unmarshal(b, &d) != nil {
		return nil
	}
	var out []Candidate
	for _, h := range d.Hits {
		u := h.URL
		if u == "" {
			u = "https://news.ycombinator.com/item?id=" + h.ObjectID
		}
		if !relevantReference(h.Title, "") {
			continue
		}
		out = append(out, referenceCandidate(h.Title, u, "Hacker News", "Topluluk gönderisi; resmî sağlayıcı değildir."))
	}
	return out
}

func parseGitHub(b []byte) []Candidate {
	var d struct {
		Items []struct {
			FullName    string `json:"full_name"`
			HTMLURL     string `json:"html_url"`
			Description string `json:"description"`
			Stars       int    `json:"stargazers_count"`
		} `json:"items"`
	}
	if json.Unmarshal(b, &d) != nil {
		return nil
	}
	var out []Candidate
	for _, h := range d.Items {
		desc := h.Description
		if desc == "" {
			desc = "GitHub deposu"
		}
		if !relevantReference(h.FullName, desc) {
			continue
		}
		out = append(out, referenceCandidate(h.FullName, h.HTMLURL, "GitHub", desc))
	}
	return out
}

func relevantReference(name, snippet string) bool {
	t := strings.ToLower(name + " " + snippet)
	free := strings.Contains(t, "free") || strings.Contains(t, "trial") || strings.Contains(t, "credit")
	if !free {
		return false
	}
	for _, k := range []string{"api", "model", "provider", "inference", "token", "llm", "ai "} {
		if strings.Contains(t, k) {
			return true
		}
	}
	return false
}

func referenceCandidate(name, link, source, snippet string) Candidate {
	if name == "" {
		name = link
	}
	sum := sha256.Sum256([]byte(link))
	return Candidate{
		ID:   "ref_" + hex.EncodeToString(sum[:8]),
		Name: name, SignupURL: "", APIBase: "", Format: "",
		Snippet: snippet, SourceName: source, SourceURL: link,
		TrustClass: "reference", TrustReason: "Topluluk/liste kaynağı; sağlayıcının resmî ücretsiz katmanı değil. İncelemek için açın.",
		Kind: "reference", VerifiedAt: config.VerifiedAt,
	}
}
