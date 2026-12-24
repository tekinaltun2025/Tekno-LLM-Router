package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
	"github.com/tekinaltun/llm-router/internal/guard"
	"github.com/tekinaltun/llm-router/internal/secure"
	"github.com/tekinaltun/llm-router/internal/store"
)

type Registry struct {
	Cfg   func() *config.Config
	Store *store.Store
	Vault *secure.Vault

	clientMu sync.Mutex
	clients  map[bool]*http.Client
}

func New(cfg func() *config.Config, st *store.Store, v *secure.Vault) *Registry {
	return &Registry{Cfg: cfg, Store: st, Vault: v}
}

// Secret resolves a provider key. Environment variables win over the encrypted
// local store; neither is ever returned to a client.
func (r *Registry) Secret(p config.Provider) (string, string, error) {
	if p.EnvVar != "" {
		if v := strings.TrimSpace(getenv(p.EnvVar)); v != "" {
			return v, "env:" + p.EnvVar, nil
		}
	}
	ct, hint, ok, err := r.Store.ProviderSecret(p.ID)
	if err != nil {
		return "", "", err
	}
	if !ok {
		return "", "missing", nil
	}
	if ct == "keyring" {
		if v, ok := keyringGet(p.ID); ok {
			return v, "keyring", nil
		}
		return "", "missing", nil
	}
	plain, err := r.Vault.Decrypt(ct)
	if err != nil {
		return "", "", err
	}
	_ = hint
	return plain, "stored:" + secure.MaskSecret(plain), nil
}

func getenv(k string) string { return os.Getenv(k) }

func (r *Registry) SetSecret(providerID, plain string) (string, error) {
	if keyringPut(providerID, plain) {
		if err := r.Store.SetProviderSecret(providerID, "keyring", "OS keyring"); err != nil {
			return "", err
		}
		return "OS keyring", nil
	}
	ct, err := r.Vault.Encrypt(plain)
	if err != nil {
		return "", err
	}
	if err := r.Store.SetProviderSecret(providerID, ct, secure.MaskSecret(plain)); err != nil {
		return "", err
	}
	return secure.MaskSecret(plain), nil
}

func (r *Registry) DeleteSecret(providerID string) {
	r.Store.DeleteProviderSecret(providerID)
	keyringDelete(providerID)
}

func (r *Registry) HasSecret(p config.Provider) bool {
	s, _, err := r.Secret(p)
	return err == nil && s != ""
}

type Target struct {
	Provider config.Provider
	Model    core.Model
	BaseURL  string
	Format   string
	Server   string
}

func (r *Registry) Resolve(m core.Model, inboundFormat string) (Target, error) {
	cfg := r.Cfg()
	p, ok := cfg.Provider(m.ProviderID)
	if !ok {
		return Target{}, fmt.Errorf("provider %s not found", m.ProviderID)
	}
	if !p.Enabled {
		return Target{}, fmt.Errorf("provider %s is disabled", p.ID)
	}
	base, format := p.ResolveBase(inboundFormat)
	if base == "" {
		return Target{}, fmt.Errorf("provider %s has no base URL", p.ID)
	}
	if err := guard.ValidateUpstreamURLBasic(base, p.AllowPrivate); err != nil {
		return Target{}, fmt.Errorf("provider %s address rejected: %w", p.ID, err)
	}
	server := ""
	if p.Kind == "openrouter" && len(p.Servers) > 0 {
		server = strings.Join(p.Servers, ",")
	}
	return Target{Provider: p, Model: m, BaseURL: strings.TrimRight(base, "/"), Format: format, Server: server}, nil
}

// optionalBearer: kimlik doğrulaması "none" olan LM Studio sağlayıcısında
// kullanıcı bir anahtar kaydettiyse o anahtar Bearer olarak gönderilir. Ağdaki
// Magnitude gibi sunucular başka cihazlardan gelen isteklere anahtar ister.
func optionalBearer(p config.Provider, key string) bool {
	return p.AuthStyle == "none" && p.Kind == "lmstudio" && key != ""
}

// hasVersionSuffix, adresin son parçası bir sürüm numarasıysa (v1, v3, v4,
// v1beta) doğru döner. Bu adresler kendi sürümünü taşır (Z.AI /v4, Volcengine
// /v3); router üstüne ikinci bir /v1 eklememeli.
func hasVersionSuffix(base string) bool {
	seg := base[strings.LastIndex(base, "/")+1:]
	if len(seg) < 2 || seg[0] != 'v' {
		return false
	}
	i := 1
	for i < len(seg) && seg[i] >= '0' && seg[i] <= '9' {
		i++
	}
	if i == 1 {
		return false
	}
	switch seg[i:] {
	case "", "beta", "alpha":
		return true
	}
	return false
}

func (t Target) Endpoint(path string) string {
	base := t.BaseURL
	switch path {
	case "chat":
		if strings.HasSuffix(base, "/chat/completions") {
			return base
		}
		if hasVersionSuffix(base) || strings.Contains(base, "/compatible-mode/") || strings.HasSuffix(base, "/openai") {
			return base + "/chat/completions"
		}
		return base + "/v1/chat/completions"
	case "messages":
		if strings.HasSuffix(base, "/messages") {
			return base
		}
		if strings.HasSuffix(base, "/v1") {
			return base + "/messages"
		}
		return base + "/v1/messages"
	case "models":
		if hasVersionSuffix(base) || strings.Contains(base, "/compatible-mode/") || strings.HasSuffix(base, "/openai") {
			return base + "/models"
		}
		return base + "/v1/models"
	}
	return base
}

// Build creates the upstream request. body is already translated and contains
// the real upstream model id.
func (r *Registry) Build(ctx context.Context, t Target, inboundFormat string, body []byte, stream bool) (*http.Request, error) {
	path := "chat"
	if t.Format == core.FormatAnthropic {
		path = "messages"
	}
	body, warn, err := r.applyServerAllowlist(t, body)
	if err != nil {
		return nil, err
	}
	_ = warn
	endpoint := t.Endpoint(path)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if stream {
		req.Header.Set("Accept", "text/event-stream")
	} else {
		req.Header.Set("Accept", "application/json")
	}
	key, _, err := r.Secret(t.Provider)
	if err != nil {
		return nil, err
	}
	switch t.Provider.AuthStyle {
	case "bearer":
		if key == "" {
			return nil, fmt.Errorf("provider %s has no API key", t.Provider.ID)
		}
		req.Header.Set("Authorization", "Bearer "+key)
	case "x-api-key":
		if key == "" {
			return nil, fmt.Errorf("provider %s has no API key", t.Provider.ID)
		}
		req.Header.Set("x-api-key", key)
	case "none":
		if optionalBearer(t.Provider, key) {
			req.Header.Set("Authorization", "Bearer "+key)
		}
	default:
		return nil, fmt.Errorf("provider %s has unknown auth style", t.Provider.ID)
	}
	if t.Format == core.FormatAnthropic && req.Header.Get("anthropic-version") == "" {
		req.Header.Set("anthropic-version", "2023-06-01")
	}
	for k, v := range t.Provider.ExtraHeaders {
		req.Header.Set(k, v)
	}
	return req, nil
}

// applyServerAllowlist forbids OpenRouter fallback outside the approved server
// list. This is the one case where we deliberately alter an otherwise
// pass-through body.
func (r *Registry) applyServerAllowlist(t Target, body []byte) ([]byte, string, error) {
	if t.Provider.Kind != "openrouter" || len(t.Provider.Servers) == 0 {
		return body, "", nil
	}
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, "", err
	}
	m["provider"] = map[string]any{"order": t.Provider.Servers, "allow_fallbacks": false}
	out, err := json.Marshal(m)
	return out, "OpenRouter sub-provider order pinned to the approved list", err
}

// Client, allowPrivate değeri başına tek bir paylaşımlı istemci döner
// (bağlantı havuzu istekler arasında yeniden kullanılır).
func (r *Registry) Client(allowPrivate bool) *http.Client {
	r.clientMu.Lock()
	defer r.clientMu.Unlock()
	if r.clients == nil {
		r.clients = map[bool]*http.Client{}
	}
	c, ok := r.clients[allowPrivate]
	if !ok {
		c = guard.SafeClient(allowPrivate, 10*time.Minute)
		r.clients[allowPrivate] = c
	}
	return c
}

// TestConnection performs a keyed, cheap request to the provider's model list
// (OpenAI-compatible) or a minimal messages request (Anthropic). It never sends
// user content.
func (r *Registry) TestConnection(ctx context.Context, providerID string) (int64, error) {
	p, ok := r.Cfg().Provider(providerID)
	if !ok {
		return 0, errors.New("provider not found")
	}
	return r.TestConnectionWith(ctx, p)
}

// probeRank: açık model (2), kapalı (1), gizli (0).
func probeRank(m core.Model) int {
	switch {
	case m.Hidden:
		return 0
	case !m.Enabled:
		return 1
	}
	return 2
}

func freeModel(m core.Model) bool {
	id := strings.ToLower(m.UpstreamID)
	return m.Free || strings.HasSuffix(id, ":free") || strings.HasSuffix(id, "/free") || strings.HasSuffix(id, "-free")
}

// TestConnectionWith, kayıtlı olmayan (düzenlenmiş) bir sağlayıcı tanımını sınar;
// kaydetmeden önce yeni adresi denemek için.
func (r *Registry) TestConnectionWith(ctx context.Context, p config.Provider) (int64, error) {
	cfg := r.Cfg()
	var pick core.Model
	for _, m := range cfg.Models {
		if m.ProviderID != p.ID {
			continue
		}
		// Ücretsiz model önce: kredisi bitmiş hesapta ücretli modeli denemek 402 verip
		// sağlayıcının açılmasını engelliyordu. Fiyat bilinmeyince (0) en ucuz seçimi yetmez.
		// Sıra: açık > kapalı > gizli; eşitlikte ücretsiz, sonra en ucuz.
		better := pick.ID == "" || probeRank(m) > probeRank(pick)
		if pick.ID != "" && probeRank(m) == probeRank(pick) {
			better = (freeModel(m) && !freeModel(pick)) ||
				(freeModel(m) == freeModel(pick) && m.Price.InputPerMTok < pick.Price.InputPerMTok)
		}
		if better {
			pick = m
		}
	}
	native := p.Kind == "anthropic" || (p.AuthStyle == "x-api-key" && p.OpenAIBaseURL == "")
	// Claude Code köprüsünde model seçmek `claude -p` çalıştırır (kotayı tüketir).
	// Sağlık testi bunun yerine /v1/models uçunu yoklar.
	if p.Kind == "claudecode" {
		pick = core.Model{}
	}
	var req *http.Request
	var err error
	start := time.Now()
	if native {
		base, format := p.ResolveBase(core.FormatAnthropic)
		if base == "" {
			return 0, errors.New("provider has no address")
		}
		if err := guard.ValidateUpstreamURLBasic(base, p.AllowPrivate); err != nil {
			return 0, err
		}
		if pick.ID == "" {
			return 0, errors.New("no model configured for this provider")
		}
		t := Target{Provider: p, BaseURL: strings.TrimRight(base, "/"), Format: format}
		body, _ := json.Marshal(map[string]any{"model": pick.UpstreamID, "max_tokens": 1,
			"messages": []any{map[string]any{"role": "user", "content": "ping"}}})
		req, err = r.Build(ctx, t, core.FormatAnthropic, body, false)
	} else {
		base, format := p.ResolveBase(core.FormatOpenAI)
		if base == "" {
			return 0, errors.New("provider has no address")
		}
		if err := guard.ValidateUpstreamURLBasic(base, p.AllowPrivate); err != nil {
			return 0, err
		}
		t := Target{Provider: p, BaseURL: strings.TrimRight(base, "/"), Format: format}
		if pick.ID != "" {
			body, _ := json.Marshal(map[string]any{"model": pick.UpstreamID, "max_tokens": 1,
				"messages": []any{map[string]any{"role": "user", "content": "ping"}}})
			req, err = r.Build(ctx, t, core.FormatOpenAI, body, false)
		} else {
			endpoint := t.Endpoint("models")
			req, err = http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
			if err == nil {
				key, _, e := r.Secret(p)
				if e != nil {
					err = e
				} else if p.AuthStyle == "bearer" && key != "" {
					req.Header.Set("Authorization", "Bearer "+key)
				} else if p.AuthStyle == "x-api-key" && key != "" {
					req.Header.Set("x-api-key", key)
				} else if optionalBearer(p, key) {
					req.Header.Set("Authorization", "Bearer "+key)
				}
				if p.AuthStyle != "none" && key == "" {
					err = fmt.Errorf("provider %s has no API key", p.ID)
				}
				for k, v := range p.ExtraHeaders {
					req.Header.Set(k, v)
				}
			}
		}
	}
	if err != nil {
		return 0, err
	}
	ApplySessionHeader(req, p, "")
	resp, err := r.Client(p.AllowPrivate).Do(req)
	if err != nil {
		return time.Since(start).Milliseconds(), err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 400 {
		return time.Since(start).Milliseconds(), fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncate(string(b), 300))
	}
	return time.Since(start).Milliseconds(), nil
}

// DiscoveredModel, sağlayıcının /v1/models yanıtındaki tek kaydı taşır.
type DiscoveredModel struct {
	ID        string
	Name      string
	Context   int64
	Endpoints []string
}

// DiscoverModels lists the models exposed by an OpenAI-compatible provider.
func (r *Registry) DiscoverModels(ctx context.Context, providerID string) ([]DiscoveredModel, error) {
	cfg := r.Cfg()
	p, ok := cfg.Provider(providerID)
	if !ok {
		return nil, errors.New("provider not found")
	}
	base, _ := p.ResolveBase(core.FormatOpenAI)
	if base == "" {
		return nil, errors.New("provider has no address")
	}
	if err := guard.ValidateUpstreamURLBasic(base, p.AllowPrivate); err != nil {
		return nil, err
	}
	t := Target{Provider: p, BaseURL: strings.TrimRight(base, "/")}
	endpoint := t.Endpoint("models")
	// Anthropic uyumlu uçlar sürüm başlığı ister ve listeyi 20'şer sayfalar.
	anthropicStyle := p.Kind == "anthropic" || p.AuthStyle == "x-api-key"
	if anthropicStyle {
		endpoint += "?limit=1000"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	if anthropicStyle {
		req.Header.Set("anthropic-version", "2023-06-01")
	}
	key, _, err := r.Secret(p)
	if err != nil {
		return nil, err
	}
	switch p.AuthStyle {
	case "bearer":
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
	case "x-api-key":
		if key != "" {
			req.Header.Set("x-api-key", key)
		}
	case "none":
		if optionalBearer(p, key) {
			req.Header.Set("Authorization", "Bearer "+key)
		}
	}
	for k, v := range p.ExtraHeaders {
		req.Header.Set(k, v)
	}
	ApplySessionHeader(req, p, "")
	resp, err := r.Client(p.AllowPrivate).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncate(string(b), 300))
	}
	var out struct {
		Data []struct {
			ID                 string   `json:"id"`
			Name               string   `json:"name"`
			DisplayName        string   `json:"display_name"`
			ContextLength      int64    `json:"context_length"`
			SupportedEndpoints []string `json:"supported_endpoints"`
		} `json:"data"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, errors.New("provider returned an unexpected model list")
	}
	seen := map[string]bool{}
	var models []DiscoveredModel
	for _, d := range out.Data {
		id := strings.TrimSpace(d.ID)
		if p.Kind == "google" {
			id = strings.TrimPrefix(id, "models/") // katalogdaki kimliklerle eşleşsin
		}
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		name := strings.TrimSpace(d.Name)
		if name == "" {
			name = strings.TrimSpace(d.DisplayName)
		}
		models = append(models, DiscoveredModel{
			ID: id, Name: name, Context: d.ContextLength,
			Endpoints: d.SupportedEndpoints,
		})
	}
	sort.Slice(models, func(i, j int) bool { return models[i].ID < models[j].ID })
	return models, nil
}

// HTTPStatusError, upstream'in HTTP hata durumunu taşır (TestModel).
type HTTPStatusError struct {
	Status int
	Body   string
}

func (e *HTTPStatusError) Error() string { return fmt.Sprintf("HTTP %d: %s", e.Status, e.Body) }

// ProbeResult, bir modele gönderilen gerçek sınama isteğinin sonucudur.
type ProbeResult struct {
	LatencyMS int64  `json:"latency_ms"`
	Reply     string `json:"reply"`     // modelin metin yanıtı (kısaltılmış)
	Thinking  bool   `json:"thinking"`  // yanıt yalnız düşünme içeriğiyle geldi
	Correct   bool   `json:"correct"`   // yanıt beklenen cevabı (12) içeriyor
	Truncated bool   `json:"truncated"` // çıktı sınırına takıldı ama model yanıt verdi
}

// ErrBadResponse: HTTP 200 geldi ama gövde geçerli bir model yanıtı değil.
var ErrBadResponse = errors.New("geçersiz yanıt")

// ErrEmptyReply: model yanıt verdi ama metin üretmedi.
var ErrEmptyReply = errors.New("boş yanıt")

const probePrompt = "What is 7+5? Answer with only the number."

// ProbeModel, tek bir upstream modele GERÇEK bir sohbet isteği gönderir ve yanıtını ayrıştırır
// (yalnız erişilebilirlik değil). Claude Code köprüsünde CLI çalıştırmaz (abonelik kotası harcanmasın):
// yalnız /v1/models listesinde olup olmadığına bakar.
func (r *Registry) ProbeModel(ctx context.Context, providerID, upstreamID string) (ProbeResult, error) {
	var res ProbeResult
	cfg := r.Cfg()
	p, ok := cfg.Provider(providerID)
	if !ok {
		return res, errors.New("provider not found")
	}
	if strings.TrimSpace(upstreamID) == "" {
		return res, errors.New("empty model id")
	}
	if p.Kind == "claudecode" {
		models, err := r.DiscoverModels(ctx, providerID)
		if err != nil {
			return res, err
		}
		for _, m := range models {
			if m.ID == upstreamID {
				return res, nil
			}
		}
		return res, fmt.Errorf("model %s köprüde yok", upstreamID)
	}
	native := p.Kind == "anthropic" || (p.AuthStyle == "x-api-key" && p.OpenAIBaseURL == "")
	format := core.FormatOpenAI
	if native {
		format = core.FormatAnthropic
	}
	base, resolved := p.ResolveBase(format)
	if base == "" {
		return res, errors.New("provider has no address")
	}
	if err := guard.ValidateUpstreamURLBasic(base, p.AllowPrivate); err != nil {
		return res, err
	}
	t := Target{Provider: p, BaseURL: strings.TrimRight(base, "/"), Format: resolved}
	send := func(limitKey string) (int, []byte, int64, error) {
		payload := map[string]any{"model": upstreamID, limitKey: 256,
			"messages": []any{map[string]any{"role": "user", "content": probePrompt}}}
		body, _ := json.Marshal(payload)
		req, err := r.Build(ctx, t, format, body, false)
		if err != nil {
			return 0, nil, 0, err
		}
		start := time.Now()
		ApplySessionHeader(req, p, "")
		resp, err := r.Client(p.AllowPrivate).Do(req)
		if err != nil {
			return 0, nil, time.Since(start).Milliseconds(), err
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return resp.StatusCode, b, time.Since(start).Milliseconds(), nil
	}
	status, b, ms, err := send("max_tokens")
	if err != nil {
		res.LatencyMS = ms
		return res, err
	}
	// Bazı yeni modeller max_tokens yerine max_completion_tokens ister.
	if status == 400 && !native && strings.Contains(string(b), "max_completion_tokens") {
		status, b, ms, err = send("max_completion_tokens")
		if err != nil {
			res.LatencyMS = ms
			return res, err
		}
	}
	res.LatencyMS = ms
	if status >= 400 {
		return res, &HTTPStatusError{Status: status, Body: truncate(string(b), 200)}
	}
	var out struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content          any    `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
				Reasoning        string `json:"reasoning"`
				ToolCalls        []any  `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Content []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			Thinking string `json:"thinking"`
		} `json:"content"`
		StopReason string `json:"stop_reason"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return res, fmt.Errorf("%w: JSON değil (%s)", ErrBadResponse, truncate(strings.TrimSpace(string(b)), 80))
	}
	var text string
	var thinking, truncated bool
	if native {
		if len(out.Content) == 0 {
			return res, fmt.Errorf("%w: içerik yok", ErrBadResponse)
		}
		for _, c := range out.Content {
			text += c.Text
			if c.Thinking != "" {
				thinking = true
			}
		}
		truncated = out.StopReason == "max_tokens"
	} else {
		if len(out.Choices) == 0 {
			return res, fmt.Errorf("%w: choices yok", ErrBadResponse)
		}
		c := out.Choices[0]
		switch v := c.Message.Content.(type) {
		case string:
			text = v
		case []any:
			for _, part := range v {
				if m, ok := part.(map[string]any); ok {
					if tx, ok := m["text"].(string); ok {
						text += tx
					}
				}
			}
		}
		thinking = c.Message.ReasoningContent != "" || c.Message.Reasoning != ""
		truncated = c.FinishReason == "length"
		if strings.TrimSpace(text) == "" && len(c.Message.ToolCalls) > 0 {
			text = "(araç çağrısı)"
		}
	}
	text = strings.TrimSpace(text)
	res.Reply = truncate(text, 120)
	res.Thinking = thinking && text == ""
	res.Truncated = truncated
	res.Correct = strings.Contains(text, "12")
	if text == "" {
		if thinking && truncated {
			// Düşünen model sınırı düşünmeye harcadı: canlı ve yanıt veriyor.
			res.Thinking = true
			return res, nil
		}
		return res, ErrEmptyReply
	}
	return res, nil
}

// TestModel, eski imza: ProbeModel'in gecikme + hata biçimi.
func (r *Registry) TestModel(ctx context.Context, providerID, upstreamID string) (int64, error) {
	res, err := r.ProbeModel(ctx, providerID, upstreamID)
	return res.LatencyMS, err
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func JoinURL(base, path string) string {
	u, err := url.Parse(base)
	if err != nil {
		return base
	}
	u.Path = strings.TrimRight(u.Path, "/") + path
	return u.String()
}

// Complete, tek bir upstream modele sistem+kullanıcı istemi gönderip düz metin yanıtı döndürür
// (yönlendirme istemiyle model seçimi gibi yönetim işleri için; akış yok).
func (r *Registry) Complete(ctx context.Context, providerID, upstreamID, system, user string, maxTokens int) (string, error) {
	cfg := r.Cfg()
	p, ok := cfg.Provider(providerID)
	if !ok {
		return "", errors.New("provider not found")
	}
	native := p.Kind == "anthropic" || (p.AuthStyle == "x-api-key" && p.OpenAIBaseURL == "")
	format := core.FormatOpenAI
	if native {
		format = core.FormatAnthropic
	}
	base, resolved := p.ResolveBase(format)
	if base == "" {
		return "", errors.New("provider has no address")
	}
	if err := guard.ValidateUpstreamURLBasic(base, p.AllowPrivate); err != nil {
		return "", err
	}
	t := Target{Provider: p, BaseURL: strings.TrimRight(base, "/"), Format: resolved}
	var payload map[string]any
	if native {
		payload = map[string]any{"model": upstreamID, "max_tokens": maxTokens, "system": system,
			"messages": []any{map[string]any{"role": "user", "content": user}}}
	} else {
		payload = map[string]any{"model": upstreamID, "max_tokens": maxTokens,
			"messages": []any{map[string]any{"role": "system", "content": system}, map[string]any{"role": "user", "content": user}}}
	}
	body, _ := json.Marshal(payload)
	req, err := r.Build(ctx, t, format, body, false)
	if err != nil {
		return "", err
	}
	ApplySessionHeader(req, p, "")
	resp, err := r.Client(p.AllowPrivate).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 400 {
		return "", &HTTPStatusError{Status: resp.StatusCode, Body: truncate(string(b), 200)}
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content any `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return "", err
	}
	if native {
		var sb strings.Builder
		for _, c := range out.Content {
			sb.WriteString(c.Text)
		}
		return sb.String(), nil
	}
	if len(out.Choices) == 0 {
		return "", errors.New("empty response")
	}
	switch v := out.Choices[0].Message.Content.(type) {
	case string:
		return v, nil
	case []any:
		var sb strings.Builder
		for _, part := range v {
			if m, ok := part.(map[string]any); ok {
				if tx, ok := m["text"].(string); ok {
					sb.WriteString(tx)
				}
			}
		}
		return sb.String(), nil
	}
	return "", errors.New("unsupported response shape")
}
