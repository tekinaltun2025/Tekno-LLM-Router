package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/tekinaltun/llm-router/internal/core"
)

const Version = 3 // 2: ses/video/pdf yetenek tahmini; 3: uydurma 32K bağlam 0 (bilinmiyor) oldu

// Official source URLs. Every seeded price row carries the URL and the date it
// was checked. Prices are never taken from memory: see docs/PRICES.md.
const (
	SourceAnthropic  = "https://docs.anthropic.com/en/docs/about-claude/pricing"
	SourceOpenAI     = "https://platform.openai.com/docs/pricing"
	SourceGoogle     = "https://ai.google.dev/gemini-api/docs/pricing"
	SourceDashScope  = "https://www.alibabacloud.com/help/en/model-studio/model-pricing"
	SourceOpenRouter = "https://openrouter.ai/api/v1/models"
	SourceLMStudio   = "https://lmstudio.ai/docs/developer/openai-compat"
	SourceClaudeCode = "https://code.claude.com/docs/en/headless"
	VerifiedAt       = "2026-12-03"
)

type Provider struct {
	ID                string            `json:"id"`
	Name              string            `json:"name"`
	Kind              string            `json:"kind"` // anthropic|openai|google|dashscope|openrouter|lmstudio|custom
	BaseURL           string            `json:"base_url"`
	OpenAIBaseURL     string            `json:"openai_base_url,omitempty"`
	AnthropicBaseURL  string            `json:"anthropic_base_url,omitempty"`
	AuthStyle         string            `json:"auth_style"` // bearer|x-api-key|none
	EnvVar            string            `json:"env_var,omitempty"`
	AllowPrivate      bool              `json:"allow_private"`
	Enabled           bool              `json:"enabled"`
	Servers           []string          `json:"servers,omitempty"` // OpenRouter allowlist
	ExtraHeaders      map[string]string `json:"extra_headers,omitempty"`
	VerifiedAt        string            `json:"verified_at,omitempty"`
	SourceURL         string            `json:"source_url,omitempty"`
	Notes             string            `json:"notes,omitempty"`
	FreeTier          bool              `json:"free_tier,omitempty"`
	NoAutoAdd         bool              `json:"no_auto_add,omitempty"` // denetim ve sınama yeni model eklemez; elle keşif ekler
	FreeRPM           int               `json:"free_rpm,omitempty"`
	FreeRPD           int               `json:"free_rpd,omitempty"`
	TrainsOnData      bool              `json:"trains_on_data,omitempty"`
	TrustClass        string            `json:"trust_class,omitempty"`
	SignupURL         string            `json:"signup_url,omitempty"`
	TermsURL          string            `json:"terms_url,omitempty"`
	RateLimitRPM      int               `json:"rate_limit_rpm,omitempty"`
	RateLimitRPD      int               `json:"rate_limit_rpd,omitempty"`
	RateLimitTPM      int               `json:"rate_limit_tpm,omitempty"`
	RateLimitTPD      int               `json:"rate_limit_tpd,omitempty"`
	MonthlyTokenQuota int64             `json:"monthly_token_quota,omitempty"`
	MaxConcurrency    int               `json:"max_concurrency,omitempty"`
	// Subscription: ücretli abonelik (sabit ücret, model başına fiyat yok); arayüz "ücretsiz" yerine bunu gösterir.
	Subscription bool `json:"subscription,omitempty"`
	// SessionHeader: sağlayıcıya konuşma kimliğinin gönderileceği istek başlığının adı (boş = gönderme).
	SessionHeader string `json:"session_header,omitempty"`
	// Billing: sağlayıcının nasıl ödendiği: "" (otomatik), "free", "subscription" ya da "credit" (ayrıntı router.CostClass).
	Billing string `json:"billing,omitempty"`
}

type RouteRule struct {
	Task      string   `json:"task"`
	Tier      string   `json:"tier"`
	Primary   string   `json:"primary"`
	Effort    string   `json:"effort"` // low|medium|high
	Fallbacks []string `json:"fallbacks"`
}

type CustomRoute struct {
	Name   string   `json:"name"`
	Models []string `json:"models"`
	// fallback = sırayla dene (hata olursa sonraki), round_robin = her istekte sıradaki, random = rastgele,
	// balanced = önce ücretsiz, sonra abonelik, sonra yerel, en son kredi (ücretli); ayrıntı router.balance
	Mode     string `json:"mode,omitempty"`
	FreeOnly bool   `json:"free_only,omitempty"` // yalnız ücretsiz ve yerel modeller; ücretli olabilecek atlanır
	// Prompt: bu yönlendirmeye hangi modellerin girmesi gerektiğinin serbest metin tarifi.
	Prompt string `json:"prompt,omitempty"`
}

type Routing struct {
	Rules               []RouteRule   `json:"rules"`
	Routes              []CustomRoute `json:"routes,omitempty"`
	IdleMinutes         int           `json:"idle_minutes"`
	DefaultTier         string        `json:"default_tier"`
	AllowModels         []string      `json:"allow_models,omitempty"`
	DenyModels          []string      `json:"deny_models,omitempty"`
	PriceCeilingPerMTok float64       `json:"price_ceiling_per_mtok"`
	SensitiveOnlyLocal  bool          `json:"sensitive_only_local"`
	MaxFallbacks        int           `json:"max_fallbacks"`
	OutputReserveTokens int64         `json:"output_reserve_tokens"`
	BaselineModel       string        `json:"baseline_model"`
	// ExplicitFallbackRoute: açıkça adı verilen model yanıt veremezse geçilecek yönlendirme (boş = yedek yok).
	ExplicitFallbackRoute string `json:"explicit_fallback_route,omitempty"`
	// BackgroundRoute: özel yönlendirmeye gelen küçük, araçsız arka plan işlerinin gideceği yönlendirme.
	BackgroundRoute string `json:"background_route,omitempty"`
}

type Budget struct {
	DailyUSD      float64 `json:"daily_usd"`
	MonthlyUSD    float64 `json:"monthly_usd"`
	WarnPercent   int     `json:"warn_percent"`
	OverageAction string  `json:"overage_action"` // stop|economy
	PerRequestUSD float64 `json:"per_request_usd"`
}

type Tunnel struct {
	Provider        string `json:"provider"` // none|tailscale|cloudflare|custom
	PublicHost      string `json:"public_host,omitempty"`
	RequireIdentity bool   `json:"require_identity"`
	ListenerPort    int    `json:"listener_port"`
}

type Sharing struct {
	Mode           string   `json:"mode"` // off|network|internet
	Interface      string   `json:"interface,omitempty"`
	AllowedCIDRs   []string `json:"allowed_cidrs,omitempty"`
	PublicHosts    []string `json:"public_hosts,omitempty"`
	TLSEnabled     bool     `json:"tls_enabled"`
	TLSCertFile    string   `json:"tls_cert_file,omitempty"`
	TLSKeyFile     string   `json:"tls_key_file,omitempty"`
	AutoOffMinutes int      `json:"auto_off_minutes"`
	Tunnel         Tunnel   `json:"tunnel"`
	MaxPeople      int      `json:"max_people"`
}

type Logging struct {
	RetentionDays  int  `json:"retention_days"`
	ContentOptIn   bool `json:"content_opt_in"`
	ContentMinutes int  `json:"content_minutes"`
	MetadataOnly   bool `json:"metadata_only"`
}

type Features struct {
	ResponseCache  bool `json:"response_cache"`
	CacheMarkers   bool `json:"cache_markers"`
	HealthChecks   bool `json:"health_checks"`
	TrimToolOutput bool `json:"trim_tool_output"`
	ShortReplies   bool `json:"short_replies"`
	PatienceMode   bool `json:"patience_mode"`
	QualitySignals bool `json:"quality_signals"`
	FreeDiscovery  bool `json:"free_discovery"`
	LocalFirst     bool `json:"local_first"`
	Classifier     bool `json:"classifier"`
	// 0 = kapalı; >0 ise belirtilen dakikada bir model listesi/sağlığı kontrol edilir.
	ModelCheckMinutes int `json:"model_check_minutes"`
}

type Consent struct {
	Accepted   bool   `json:"accepted"`
	AcceptedAt string `json:"accepted_at,omitempty"`
}

type FreebieSource struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	URL        string `json:"url"`
	SavedPath  string `json:"saved_path,omitempty"`
	Enabled    bool   `json:"enabled"`
	VerifiedAt string `json:"verified_at"`
}

// Quota, elle girilen üçüncü taraf kota kaydıdır (anahtar içermez).
// Group: commandcode | alibaba | other. Unit: örn. "USD", "token", "istek".
type Quota struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Group   string  `json:"group"`
	Unit    string  `json:"unit"`
	Limit   float64 `json:"limit"`
	Used    float64 `json:"used"`
	ResetAt string  `json:"reset_at,omitempty"`
	Note    string  `json:"note,omitempty"`
}

type Freebies struct {
	Sources        []FreebieSource `json:"sources"`
	AllowWebSearch bool            `json:"allow_web_search"`
	ScanModel      string          `json:"scan_model"`
	MaxScanUSD     float64         `json:"max_scan_usd"`
}

type Connect struct {
	Enabled       bool   `json:"enabled"`
	ListenHost    string `json:"listen_host"`
	ListenPort    int    `json:"listen_port"`
	ServerURL     string `json:"server_url,omitempty"`
	PinnedSPKI    string `json:"pinned_spki_sha256,omitempty"`
	RequireSigned bool   `json:"require_signed"`
}

type Config struct {
	Version   int          `json:"version"`
	Language  string       `json:"language"` // tr|en
	Theme     string       `json:"theme"`    // sinyal|sinyal-gece|prizma|klasik
	UIMode    string       `json:"ui_mode"`  // basic|advanced (arayüz kipi)
	APIHost   string       `json:"api_host"`
	APIPort   int          `json:"api_port"`
	AdminHost string       `json:"admin_host"`
	AdminPort int          `json:"admin_port"`
	Providers []Provider   `json:"providers"`
	Models    []core.Model `json:"models"`
	Routing   Routing      `json:"routing"`
	Budget    Budget       `json:"budget"`
	Sharing   Sharing      `json:"sharing"`
	Logging   Logging      `json:"logging"`
	Features  Features     `json:"features"`
	Freebies  Freebies     `json:"freebies"`
	Quotas    []Quota      `json:"quotas"`
	Connect   Connect      `json:"connect"`
	Consent   Consent      `json:"consent"`
	UpdatedAt string       `json:"updated_at"`

	// RemovedModels: kullanıcının katalogdan sildiği modeller (sağlayıcı kimliği →
	// upstream kimlikleri). Keşif bunları geri eklemez; elle ekleme listeden çıkarır.
	RemovedModels map[string][]string `json:"removed_models,omitempty"`

	// classified: Normalize sırasında etiketler değişti mi (kalıcılaştırma için).
	classified bool
}

// ValidTheme, yönetim ekranının bilinen tema kimliklerinden biri mi.
func ValidTheme(id string) bool {
	return id == "sinyal" || id == "sinyal-gece" || id == "prizma" || id == "klasik"
}

// ValidUIMode, arayüz kipi değeri geçerli mi (basic|advanced).
func ValidUIMode(m string) bool { return m == "basic" || m == "advanced" }

func Default() *Config {
	c := &Config{
		Version:   Version,
		Language:  "tr",
		Theme:     "prizma",
		UIMode:    "basic",
		APIHost:   "127.0.0.1",
		APIPort:   8787,
		AdminHost: "127.0.0.1",
		AdminPort: 8788,
		Providers: defaultProviders(),
		Models:    defaultModels(),
		Routing: Routing{
			IdleMinutes:         45,
			DefaultTier:         core.TierBalanced,
			MaxFallbacks:        4,
			OutputReserveTokens: 1024,
			PriceCeilingPerMTok: 0,
			BaselineModel:       "anthropic/claude-fable-5-2",
			SensitiveOnlyLocal:  true,
			Rules:               defaultRules(),
		},
		Budget: Budget{
			DailyUSD:      10,
			MonthlyUSD:    100,
			WarnPercent:   80,
			OverageAction: "stop",
			PerRequestUSD: 2,
		},
		Sharing: Sharing{
			Mode:           "off",
			AutoOffMinutes: 120,
			MaxPeople:      20,
			Tunnel: Tunnel{
				Provider:        "none",
				RequireIdentity: true,
				ListenerPort:    8799,
			},
		},
		Logging: Logging{
			RetentionDays:  30,
			ContentOptIn:   false,
			ContentMinutes: 60,
			MetadataOnly:   true,
		},
		Features: Features{
			ResponseCache:  false,
			CacheMarkers:   true,
			HealthChecks:   true,
			TrimToolOutput: false,
			QualitySignals: true,
			FreeDiscovery:  true,
			Classifier:     false,
		},
		Freebies: Freebies{
			AllowWebSearch: false,
			MaxScanUSD:     0.25,
			Sources:        defaultFreebieSources(),
		},
		Connect: Connect{
			Enabled:       true,
			ListenHost:    "127.0.0.1",
			ListenPort:    8790,
			RequireSigned: true,
		},
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	return c
}

func defaultProviders() []Provider {
	return []Provider{
		{
			ID: "anthropic", Name: "Anthropic", Kind: "anthropic",
			BaseURL:          "https://api.anthropic.com",
			OpenAIBaseURL:    "https://api.anthropic.com/v1",
			AnthropicBaseURL: "https://api.anthropic.com",
			AuthStyle:        "x-api-key", EnvVar: "ANTHROPIC_API_KEY", Enabled: true,
			VerifiedAt: VerifiedAt, SourceURL: SourceAnthropic,
			Notes: "Anthropic, Messages API. OpenAI SDK compatibility at /v1.",
		},
		{
			ID: "openai", Name: "OpenAI", Kind: "openai",
			BaseURL:   "https://api.openai.com/v1",
			AuthStyle: "bearer", EnvVar: "OPENAI_API_KEY", Enabled: true,
			VerifiedAt: VerifiedAt, SourceURL: SourceOpenAI,
			Notes: "Chat Completions and Responses API.",
		},
		{
			ID: "google", Name: "Google Gemini", Kind: "google",
			BaseURL:   "https://generativelanguage.googleapis.com/v1beta/openai",
			AuthStyle: "bearer", EnvVar: "GEMINI_API_KEY", Enabled: true,
			VerifiedAt: VerifiedAt, SourceURL: SourceGoogle,
			Notes: "OpenAI-compatible endpoint; also native v1beta for Gemini format.",
		},
		{
			ID: "dashscope", Name: "Alibaba DashScope", Kind: "dashscope",
			BaseURL:   "https://dashscope-intl.aliyuncs.com/compatible-mode/v1",
			AuthStyle: "bearer", EnvVar: "DASHSCOPE_API_KEY", Enabled: true,
			VerifiedAt: VerifiedAt, SourceURL: SourceDashScope,
			Notes: "International (Singapore) OpenAI-compatible mode.",
		},
		{
			ID: "openrouter", Name: "OpenRouter", Kind: "openrouter",
			BaseURL:   "https://openrouter.ai/api/v1",
			AuthStyle: "bearer", EnvVar: "OPENROUTER_API_KEY", Enabled: true,
			VerifiedAt: VerifiedAt, SourceURL: SourceOpenRouter,
			Servers: []string{"anthropic", "openai", "google-ai-studio", "alibaba", "deepseek"},
			ExtraHeaders: map[string]string{
				"HTTP-Referer": "http://127.0.0.1:8788",
				"X-Title":      "llm-router",
			},
			Notes: "Sub-provider allowlist enforces A6; empty means OpenRouter default.",
		},
		{
			ID: "lmstudio", Name: "LM Studio (local)", Kind: "lmstudio",
			BaseURL:   "http://127.0.0.1:1234/v1",
			AuthStyle: "none", AllowPrivate: true, Enabled: true,
			VerifiedAt: VerifiedAt, SourceURL: SourceLMStudio,
			Notes: "Local OpenAI-compatible server. Start the LM Studio server on port 1234; the connection test discovers its loaded models.",
		},
		{
			ID: "claudecode", Name: "Claude Code (abonelik)", Kind: "claudecode",
			BaseURL:   "http://127.0.0.1:8791/v1",
			AuthStyle: "none", AllowPrivate: true, Enabled: true,
			VerifiedAt: VerifiedAt, SourceURL: SourceClaudeCode,
			Notes: "Yerel köprü: resmî claude CLI'sini kullanıcının abonelik oturumuyla çalıştırır (token kopyalanmaz, araçlar kapalı). Veri Anthropic'e gider; yalnız kişisel/yerel kullanım içindir. Köprü servisi: llm-router-claude-bridge (127.0.0.1:8791).",
		},
		{
			ID: "custom-openai", Name: "Custom OpenAI-compatible", Kind: "custom",
			BaseURL: "", AuthStyle: "bearer", Enabled: false,
			Notes: "Add base URL and approve it explicitly. HTTPS unless private is allowed.",
		},
		{
			ID: "custom-anthropic", Name: "Custom Anthropic-compatible", Kind: "custom",
			BaseURL: "", AuthStyle: "x-api-key", Enabled: false,
			Notes: "Add base URL and approve it explicitly. HTTPS unless private is allowed.",
		},
	}
}

func model(id, provider, upstream, name string, ctx, out int64, quality, speed string,
	in, op, cw, cr float64, caps []string, src string) core.Model {
	return core.Model{
		ID: id, ProviderID: provider, UpstreamID: upstream, DisplayName: name,
		ContextWindow: ctx, MaxOutput: out, Capabilities: caps, Quality: quality,
		Speed: speed, Enabled: true, SourceURL: src, VerifiedAt: VerifiedAt,
		Price: core.Price{
			InputPerMTok: in, OutputPerMTok: op,
			CacheWritePerMTok: cw, CacheReadPerMTok: cr,
			CacheTTLSeconds: 300, MinCacheTokens: 1024,
		},
	}
}

func defaultModels() []core.Model {
	text := []string{core.CapText, core.CapTools, core.CapThinking, core.CapCaching}
	plain := []string{core.CapText}
	vision := []string{core.CapText, core.CapVision, core.CapTools, core.CapThinking, core.CapCaching}
	m := []core.Model{
		// Anthropic — https://docs.anthropic.com/en/docs/about-claude/pricing
		model("anthropic/claude-fable-5-2", "anthropic", "claude-fable-5-2", "Claude Fable 5.2", 1_000_000, 128_000, core.TierBest, "normal", 8, 40, 10, 0.20, vision, SourceAnthropic),
		model("anthropic/claude-opus-5-5", "anthropic", "claude-opus-5-5", "Claude Opus 5.5", 1_000_000, 128_000, core.TierBest, "normal", 4, 20, 5, 0.20, vision, SourceAnthropic),
		model("anthropic/claude-sonnet-5-5", "anthropic", "claude-sonnet-5-5", "Claude Sonnet 5.5", 1_000_000, 128_000, core.TierBalanced, "fast", 2, 10, 2.5, 0.10, vision, SourceAnthropic),
		model("anthropic/claude-haiku-5-5", "anthropic", "claude-haiku-5-5", "Claude Haiku 5.5", 1_000_000, 128_000, core.TierEconomy, "fast", 0.10, 0.50, 0.125, 0.01, vision, SourceAnthropic),
		// OpenAI — https://platform.openai.com/docs/pricing
		model("openai/gpt-6.2-astra", "openai", "gpt-6.2-astra", "GPT-6.2 Astra", 1_050_000, 128_000, core.TierBest, "normal", 8, 40, 10, 0.40, vision, SourceOpenAI),
		model("openai/gpt-6.2-sol", "openai", "gpt-6.2-sol", "GPT-6.2 Sol", 1_050_000, 128_000, core.TierBalanced, "fast", 2, 10, 2.5, 0.10, vision, SourceOpenAI),
		model("openai/gpt-6-astra", "openai", "gpt-6-astra", "GPT-6 Astra", 1_050_000, 128_000, core.TierBest, "normal", 10, 50, 12.5, 1.00, vision, SourceOpenAI),
		model("openai/gpt-6.1-sol", "openai", "gpt-6.1-sol", "GPT-6.1 Sol", 1_050_000, 128_000, core.TierBalanced, "fast", 2, 10, 2.5, 0.10, vision, SourceOpenAI),
		// Google — https://ai.google.dev/gemini-api/docs/pricing
		model("google/gemini-4-carbon", "google", "gemini-4-carbon", "Gemini 4 Carbon", 1_048_576, 65_536, core.TierBest, "normal", 4, 20, 0, 0.20, vision, SourceGoogle),
		model("google/gemini-4-neon", "google", "gemini-4-neon", "Gemini 4 Neon", 1_048_576, 65_536, core.TierBest, "fast", 3, 15, 0, 0.15, vision, SourceGoogle),
		model("google/gemini-4-hydrogen", "google", "gemini-4-hydrogen", "Gemini 4 Hydrogen", 1_048_576, 65_536, core.TierBalanced, "fast", 1.5, 7.5, 0, 0.075, vision, SourceGoogle),
		model("google/gemini-2.5-flash-lite", "google", "gemini-2.5-flash-lite", "Gemini 2.5 Flash-Lite", 1_048_576, 65_536, core.TierEconomy, "fast", 0.10, 0.40, 0, 0.01, vision, SourceGoogle),
		// DashScope — https://www.alibabacloud.com/help/en/model-studio/model-pricing
		model("dashscope/qwen4-max", "dashscope", "qwen4-max", "Qwen4 Max", 1_000_000, 65_536, core.TierBest, "normal", 1.5, 4.5, 1.875, 0.15, vision, SourceDashScope),
		model("dashscope/qwen3.8-max", "dashscope", "qwen3.8-max", "Qwen3.8 Max", 1_000_000, 65_536, core.TierBest, "normal", 2, 6, 2.5, 0.20, vision, SourceDashScope),
		model("dashscope/qwen3.7-plus", "dashscope", "qwen3.7-plus", "Qwen3.7 Plus", 1_000_000, 65_536, core.TierBalanced, "fast", 0.40, 1.60, 0.50, 0.04, vision, SourceDashScope),
		model("dashscope/qwen3.8-flash", "dashscope", "qwen3.8-flash", "Qwen3.8 Flash", 1_000_000, 65_536, core.TierEconomy, "fast", 0.15, 0.47, 0.1875, 0.015, vision, SourceDashScope),
		// DashScope DeepSeek: peak 08:00-22:00 UTC+8; off-peak 22:00-08:00.
		{
			ID: "dashscope/deepseek-v4.1-flash", ProviderID: "dashscope", UpstreamID: "deepseek-v4.1-flash",
			DisplayName: "DeepSeek V4.1 Flash (DashScope)", ContextWindow: 1_048_576, MaxOutput: 65_536,
			Capabilities: text, Quality: core.TierEconomy, Speed: "fast", Enabled: true,
			SourceURL: SourceDashScope, VerifiedAt: VerifiedAt,
			Price: core.Price{
				InputPerMTok: 0.30, OutputPerMTok: 1.20, CacheWritePerMTok: 0.375, CacheReadPerMTok: 0.03,
				CacheTTLSeconds: 300, MinCacheTokens: 1024,
				TimeWindows: []core.TimeWindow{{Start: "22:00", End: "08:00", TZ: "Asia/Shanghai", Multiplier: 0.5}},
			},
			Notes: "Off-peak 22:00-08:00 UTC+8 at 50%. Peak/off-peak verified 2026-12-03.",
		},
		// OpenRouter — https://openrouter.ai/api/v1/models
		model("openrouter/anthropic/claude-fable-5.2", "openrouter", "anthropic/claude-fable-5.2", "Claude Fable 5.2 (OpenRouter)", 1_000_000, 128_000, core.TierBest, "normal", 8, 40, 10, 0.20, vision, SourceOpenRouter),
		model("openrouter/openai/gpt-6.2-sol", "openrouter", "openai/gpt-6.2-sol", "GPT-6.2 Sol (OpenRouter)", 1_050_000, 128_000, core.TierBalanced, "fast", 2, 10, 2.5, 0.10, vision, SourceOpenRouter),
		model("openrouter/google/gemini-4-hydrogen", "openrouter", "google/gemini-4-hydrogen", "Gemini 4 Hydrogen (OpenRouter)", 1_048_576, 65_536, core.TierBalanced, "fast", 1.5, 7.5, 0, 0.075, vision, SourceOpenRouter),
		model("openrouter/qwen/qwen4-max", "openrouter", "qwen/qwen4-max", "Qwen4 Max (OpenRouter)", 1_000_000, 65_536, core.TierBest, "normal", 1.425, 4.275, 1.78125, 0.07125, vision, SourceOpenRouter),
		// Claude Code köprüsü — abonelik kotasından, yerel CLI üzerinden.
		model("claudecode/sonnet", "claudecode", "sonnet", "Claude Code · Sonnet", 200_000, 64_000, core.TierBalanced, "normal", 0, 0, 0, 0, plain, SourceClaudeCode),
		model("claudecode/opus", "claudecode", "opus", "Claude Code · Opus", 200_000, 64_000, core.TierBest, "normal", 0, 0, 0, 0, plain, SourceClaudeCode),
		model("claudecode/haiku", "claudecode", "haiku", "Claude Code · Haiku", 200_000, 32_000, core.TierEconomy, "fast", 0, 0, 0, 0, plain, SourceClaudeCode),
		// LM Studio models are discovered from the local /v1/models endpoint
		// when the provider connection test runs, so none are seeded here.
	}
	// Haiku 5.5 long-context tier: 0.5 / 2.5 / 0.625 / 0.05 above 100k tokens.
	for i := range m {
		m[i].Capabilities = UnionCaps(m[i].Capabilities, inferModelCaps(m[i])...)
		if m[i].ID == "anthropic/claude-haiku-5-5" {
			m[i].Price.Tiers = []core.PriceTier{{
				UpTo: 100_000, InputPerMTok: 0.10, OutputPerMTok: 0.50,
				CacheWritePerMTok: 0.125, CacheReadPerMTok: 0.01,
			}, {
				UpTo: 0, InputPerMTok: 0.50, OutputPerMTok: 2.50,
				CacheWritePerMTok: 0.625, CacheReadPerMTok: 0.05,
			}}
		}
		if m[i].ID == "dashscope/qwen3.7-plus" {
			m[i].Price.Tiers = []core.PriceTier{{
				UpTo: 256_000, InputPerMTok: 0.40, OutputPerMTok: 1.60,
				CacheWritePerMTok: 0.50, CacheReadPerMTok: 0.04,
			}, {
				UpTo: 0, InputPerMTok: 1.20, OutputPerMTok: 4.80,
				CacheWritePerMTok: 1.50, CacheReadPerMTok: 0.12,
			}}
		}
	}
	return m
}

func defaultRules() []RouteRule {
	return []RouteRule{
		{Task: core.TaskDefault, Tier: core.TierEconomy, Primary: "dashscope/qwen3.8-flash", Effort: "low", Fallbacks: []string{"google/gemini-2.5-flash-lite", "anthropic/claude-haiku-5-5"}},
		{Task: core.TaskDefault, Tier: core.TierBalanced, Primary: "anthropic/claude-sonnet-5-5", Effort: "medium", Fallbacks: []string{"openai/gpt-6.2-sol", "dashscope/qwen3.7-plus", "google/gemini-4-hydrogen", "anthropic/claude-haiku-5-5"}},
		{Task: core.TaskDefault, Tier: core.TierBest, Primary: "anthropic/claude-fable-5-2", Effort: "high", Fallbacks: []string{"anthropic/claude-opus-5-5", "openai/gpt-6.2-astra", "google/gemini-4-carbon"}},

		{Task: core.TaskBackground, Tier: core.TierEconomy, Primary: "dashscope/qwen3.8-flash", Effort: "low", Fallbacks: []string{"google/gemini-2.5-flash-lite", "anthropic/claude-haiku-5-5"}},
		{Task: core.TaskBackground, Tier: core.TierBalanced, Primary: "google/gemini-4-hydrogen", Effort: "low", Fallbacks: []string{"anthropic/claude-haiku-5-5", "openai/gpt-6.2-sol"}},
		{Task: core.TaskBackground, Tier: core.TierBest, Primary: "anthropic/claude-sonnet-5-5", Effort: "medium", Fallbacks: []string{"openai/gpt-6.2-sol", "google/gemini-4-neon"}},

		{Task: core.TaskDeepThinking, Tier: core.TierEconomy, Primary: "dashscope/qwen3.7-plus", Effort: "medium", Fallbacks: []string{"anthropic/claude-haiku-5-5", "google/gemini-4-hydrogen"}},
		{Task: core.TaskDeepThinking, Tier: core.TierBalanced, Primary: "anthropic/claude-sonnet-5-5", Effort: "high", Fallbacks: []string{"openai/gpt-6.2-sol", "google/gemini-4-neon", "dashscope/qwen4-max"}},
		{Task: core.TaskDeepThinking, Tier: core.TierBest, Primary: "anthropic/claude-fable-5-2", Effort: "high", Fallbacks: []string{"anthropic/claude-opus-5-5", "openai/gpt-6.2-astra", "google/gemini-4-carbon"}},

		{Task: core.TaskLongContext, Tier: core.TierEconomy, Primary: "google/gemini-2.5-flash-lite", Effort: "low", Fallbacks: []string{"dashscope/qwen3.8-flash", "anthropic/claude-haiku-5-5"}},
		{Task: core.TaskLongContext, Tier: core.TierBalanced, Primary: "google/gemini-4-hydrogen", Effort: "medium", Fallbacks: []string{"anthropic/claude-sonnet-5-5", "openai/gpt-6.2-sol", "dashscope/qwen3.7-plus"}},
		{Task: core.TaskLongContext, Tier: core.TierBest, Primary: "google/gemini-4-carbon", Effort: "high", Fallbacks: []string{"anthropic/claude-fable-5-2", "anthropic/claude-opus-5-5", "openai/gpt-6.2-astra"}},

		{Task: core.TaskWebSearch, Tier: core.TierEconomy, Primary: "google/gemini-2.5-flash-lite", Effort: "low", Fallbacks: []string{"dashscope/qwen3.8-flash", "anthropic/claude-haiku-5-5"}},
		{Task: core.TaskWebSearch, Tier: core.TierBalanced, Primary: "google/gemini-4-hydrogen", Effort: "medium", Fallbacks: []string{"openai/gpt-6.2-sol", "anthropic/claude-sonnet-5-5"}},
		{Task: core.TaskWebSearch, Tier: core.TierBest, Primary: "google/gemini-4-carbon", Effort: "high", Fallbacks: []string{"anthropic/claude-fable-5-2", "openai/gpt-6.2-astra"}},
	}
}

func defaultFreebieSources() []FreebieSource {
	return []FreebieSource{
		{ID: "openrouter-free", Name: "OpenRouter free models", URL: "https://openrouter.ai/models?max_price=0", Enabled: true, VerifiedAt: VerifiedAt},
		{ID: "google-free", Name: "Google Gemini API free tier", URL: "https://ai.google.dev/gemini-api/docs/pricing", Enabled: true, VerifiedAt: VerifiedAt},
		{ID: "groq-free", Name: "Groq free tier", URL: "https://console.groq.com/docs/rate-limits", Enabled: false, VerifiedAt: VerifiedAt},
	}
}

func (c *Config) Clone() *Config {
	b, _ := json.Marshal(c)
	var out Config
	_ = json.Unmarshal(b, &out)
	return &out
}

func Load(path string, createIfMissing bool) (*Config, bool, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) && createIfMissing {
		c := Default()
		if err := c.Save(path); err != nil {
			return nil, false, err
		}
		return c, true, nil
	}
	if err != nil {
		return nil, false, err
	}
	var c Config
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return nil, false, fmt.Errorf("config %s: %w", path, err)
	}
	retired := false
	for _, p := range c.Providers {
		if p.ID == "ollama" {
			retired = true
			break
		}
	}
	needsClaude := true
	if _, ok := c.Provider("claudecode"); ok {
		needsClaude = false
		for _, id := range []string{"claudecode/sonnet", "claudecode/opus", "claudecode/haiku"} {
			if _, ok := c.Model(id); !ok {
				needsClaude = true
				break
			}
		}
	}
	// Elle düzenlenmiş dosyadaki kopuk başvuru açılışı engellemesin.
	if gone := c.ClearDanglingRoutes(); len(gone) > 0 {
		log.Printf("config: olmayan yönlendirmeye başvuru yok sayıldı: %s", strings.Join(gone, ", "))
	}
	c.Normalize()
	if retired || needsClaude || c.classified {
		// Persist one-time migrations and refreshed model classifications.
		if err := c.Save(path); err != nil {
			return nil, false, err
		}
	}
	return &c, false, nil
}

func (c *Config) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	c.Normalize()
	c.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// resetGuessedContext, eski sürümlerin bağlam bildirmeyen modellere yazdığı 32768
// varsayılanını 0'a (bilinmiyor) çeker. Yalnız keşfedilen ve elle eklenen kayıtlar.
func (c *Config) resetGuessedContext() {
	for i := range c.Models {
		m := &c.Models[i]
		if m.ContextWindow == 32_768 && (m.Notes == "Added manually." || strings.HasPrefix(m.Notes, "Discovered from ")) {
			m.ContextWindow = 0
		}
	}
}

func (c *Config) Normalize() {
	needMediaCaps := c.Version < 2
	needContextReset := c.Version < 3
	if c.Version == 0 {
		c.Version = Version
	}
	if c.Language != "en" {
		c.Language = "tr"
	}
	if !ValidTheme(c.Theme) {
		c.Theme = "prizma"
	}
	// Alanı olmayan eski yapılandırmalar sade (basic) kipte açılır.
	if c.UIMode != "advanced" {
		c.UIMode = "basic"
	}
	if c.APIHost == "" || c.APIHost == "0.0.0.0" || c.APIHost == "::" {
		c.APIHost = "127.0.0.1"
	}
	if c.AdminHost == "" || c.AdminHost == "0.0.0.0" || c.AdminHost == "::" {
		c.AdminHost = "127.0.0.1"
	}
	if c.APIPort == 0 {
		c.APIPort = 8787
	}
	if c.AdminPort == 0 {
		c.AdminPort = 8788
	}
	if c.AdminPort == c.APIPort {
		c.AdminPort = c.APIPort + 1
	}
	if c.Routing.IdleMinutes < 30 || c.Routing.IdleMinutes > 60 {
		c.Routing.IdleMinutes = 45
	}
	if c.Routing.DefaultTier == "" {
		c.Routing.DefaultTier = core.TierBalanced
	}
	if c.Routing.MaxFallbacks <= 0 {
		c.Routing.MaxFallbacks = 4
	}
	if c.Routing.OutputReserveTokens <= 0 {
		c.Routing.OutputReserveTokens = 1024
	}
	if c.Budget.OverageAction != "economy" {
		c.Budget.OverageAction = "stop"
	}
	if c.Budget.WarnPercent <= 0 || c.Budget.WarnPercent > 100 {
		c.Budget.WarnPercent = 80
	}
	if c.Sharing.Mode != "network" && c.Sharing.Mode != "internet" {
		c.Sharing.Mode = "off"
	}
	if c.Sharing.MaxPeople <= 0 {
		c.Sharing.MaxPeople = 20
	}
	if c.Sharing.Tunnel.Provider == "" {
		c.Sharing.Tunnel.Provider = "none"
	}
	if c.Sharing.Tunnel.ListenerPort == 0 {
		c.Sharing.Tunnel.ListenerPort = 8799
	}
	if c.Logging.RetentionDays <= 0 {
		c.Logging.RetentionDays = 30
	}
	if c.Connect.ListenHost == "" {
		c.Connect.ListenHost = "127.0.0.1"
	}
	if c.Connect.ListenPort == 0 {
		c.Connect.ListenPort = 8790
	}
	if c.Features.ModelCheckMinutes < 0 || c.Features.ModelCheckMinutes > 1440 {
		c.Features.ModelCheckMinutes = 0
	}
	// Her kontrol tüm modelleri sınar: en kısa aralık 15 dk (1-14 yükseltilir).
	if c.Features.ModelCheckMinutes > 0 && c.Features.ModelCheckMinutes < 15 {
		c.Features.ModelCheckMinutes = 15
	}
	c.migrateLocalProvider()
	c.ensureClaudeCode()
	c.ensureToolCaps()
	if needMediaCaps {
		c.ensureMediaCaps()
		c.Version = Version
		c.classified = true
	}
	if needContextReset {
		c.resetGuessedContext()
		c.Version = Version
		c.classified = true
	}
	c.NormalizeModelIDs()
	c.pruneDanglingRouteModels()
	for i := range c.Quotas {
		if c.Quotas[i].ID == "" {
			c.Quotas[i].ID = fmt.Sprintf("q_legacy%d", i+1)
			c.classified = true
		}
	}
	// Load tarafında kalıcılaştırma için sonucu sakla (önceki adımların
	// işaretini ezme).
	c.classified = c.classifyUnsetModels() || c.classified
	for i := range c.Routing.Routes {
		switch c.Routing.Routes[i].Mode {
		case "fallback", "round_robin", "random", "balanced":
		default:
			c.Routing.Routes[i].Mode = "fallback"
		}
	}
	sort.Slice(c.Providers, func(i, j int) bool { return c.Providers[i].ID < c.Providers[j].ID })
	sort.Slice(c.Models, func(i, j int) bool { return c.Models[i].ID < c.Models[j].ID })
}

// NormalizeModelIDs, keşiften gelen çok slash'lı kimlikleri istemcilerin
// ayrıştırabileceği tek slash'lı biçime çevirir:
//
//	custom-commandcode-393/MiniMaxAI/MiniMax-M2.5
//	→ commandcode/minimax-m2-5
//
// Sağlayıcının öneki, o sağlayıcının mevcut tek slash'lı modellerinden alınır;
// yoksa sağlayıcı adından türetilir. Zaten tek slash'lı kimlikler ve slaşsız
// özel adlar değiştirilmez. Yönlendirme/kural referansları da güncellenir.
// Idempotenttir.
func (c *Config) NormalizeModelIDs() {
	prefixes := map[string]string{}
	rename := map[string]string{}
	taken := map[string]bool{}
	for _, m := range c.Models {
		taken[m.ID] = true
	}
	for i := range c.Models {
		m := &c.Models[i]
		slash := strings.Index(m.ID, "/")
		if slash < 0 {
			continue // slaşsız özel ad: kullanıcıya ait
		}
		curPrefix := m.ID[:slash]
		base := slugify(lastSegment(m.UpstreamID))
		if base == "" {
			base = slugify(m.DisplayName)
		}
		if strings.Count(m.ID, "/") == 1 {
			// Tek slash'lı kimlik yalnız otomatik türetilmiş önek taşıyorsa ve
			// son parçası upstream adıyla aynıysa düzeltilir. Elle verilmiş
			// takma adlar (ID ≠ sağlayıcı/upstream) korunur.
			if !isGeneratedPrefix(curPrefix, m.ProviderID) ||
				slugify(lastSegment(m.ID)) != base {
				continue
			}
		}
		prefix, ok := prefixes[m.ProviderID]
		if !ok {
			prefix = c.providerPrefix(m.ProviderID)
			prefixes[m.ProviderID] = prefix
		}
		newID := prefix + "/" + base
		cand, n := newID, 2
		for taken[cand] {
			cand = fmt.Sprintf("%s-%d", newID, n)
			n++
		}
		taken[cand] = true
		rename[m.ID] = cand
		m.ID = cand
	}
	if len(rename) == 0 {
		return
	}
	renameList := func(ids []string) {
		for j, id := range ids {
			if n, ok := rename[id]; ok {
				ids[j] = n
			}
		}
	}
	renameList(c.Routing.AllowModels)
	renameList(c.Routing.DenyModels)
	if n, ok := rename[c.Routing.BaselineModel]; ok {
		c.Routing.BaselineModel = n
	}
	if n, ok := rename[c.Freebies.ScanModel]; ok {
		c.Freebies.ScanModel = n
	}
	for i := range c.Routing.Routes {
		for j, id := range c.Routing.Routes[i].Models {
			if n, ok := rename[id]; ok {
				c.Routing.Routes[i].Models[j] = n
			}
		}
	}
	for i := range c.Routing.Rules {
		if n, ok := rename[c.Routing.Rules[i].Primary]; ok {
			c.Routing.Rules[i].Primary = n
		}
		for j, id := range c.Routing.Rules[i].Fallbacks {
			if n, ok := rename[id]; ok {
				c.Routing.Rules[i].Fallbacks[j] = n
			}
		}
	}
	c.classified = true
}

// providerPrefix, sağlayıcının modellerinde kullanılan "sağlayıcı" önekini
// bulur: önce mevcut tek slash'lı modellerin en yaygın öneki, yoksa sağlayıcı
// adından türetilen slug.
func (c *Config) providerPrefix(providerID string) string {
	counts := map[string]int{}
	for _, m := range c.Models {
		if m.ProviderID != providerID || strings.Count(m.ID, "/") != 1 {
			continue
		}
		p := m.ID[:strings.Index(m.ID, "/")]
		if isGeneratedPrefix(p, providerID) {
			continue // "custom-…" / "free-…" üretilmiş önek, tercih edilmez
		}
		counts[p]++
	}
	best, bestN := "", 0
	for p, n := range counts {
		if n > bestN || (n == bestN && p < best) {
			best, bestN = p, n
		}
	}
	if best != "" {
		return best
	}
	for _, p := range c.Providers {
		if p.ID == providerID {
			if s := slugify(p.Name); s != "" {
				return s
			}
			return slugify(p.ID)
		}
	}
	return slugify(providerID)
}

// UniqueModelID, yeni keşfedilen bir model için çakışmayan kanonik kimlik
// üretir: "sağlayıcıÖneki/model".
func (c *Config) UniqueModelID(providerID, upstreamID string) string {
	base := slugify(lastSegment(upstreamID))
	if base == "" {
		base = slugify(upstreamID)
	}
	newID := c.providerPrefix(providerID) + "/" + base
	taken := map[string]bool{}
	for _, m := range c.Models {
		taken[m.ID] = true
	}
	cand, n := newID, 2
	for taken[cand] {
		cand = fmt.Sprintf("%s-%d", newID, n)
		n++
	}
	return cand
}

// isGeneratedPrefix, kimlik önekinin sağlayıcı kimliğinden otomatik türetilmiş
// ("custom-…", "free-…") olduğunu söyler; bunların yerine sağlayıcı adı tercih edilir.
func isGeneratedPrefix(prefix, providerID string) bool {
	return prefix == providerID &&
		(strings.HasPrefix(providerID, "custom-") || strings.HasPrefix(providerID, "free-"))
}

// lastSegment, "vendor/model" biçimindeki upstream kimliğin son parçasını döner.
func lastSegment(s string) string {
	if i := strings.LastIndex(s, "/"); i >= 0 && i+1 < len(s) {
		return s[i+1:]
	}
	return s
}

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	dash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
			continue
		}
		if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

// ensureToolCaps, sağlayıcıdan keşfedilen OpenAI-uyumlu modellere "tools"
// yeteneği ekler. Bu modeller function calling destekler; aksi hâlde araç
// kullanan istemciler (Hermes, Cline...) tüm modelleri reddediyordu.
func (c *Config) ensureToolCaps() {
	kinds := map[string]string{}
	for _, p := range c.Providers {
		kinds[p.ID] = p.Kind
	}
	change := false
	for i := range c.Models {
		m := &c.Models[i]
		if !strings.Contains(m.Notes, "Discovered from") {
			continue
		}
		k := kinds[m.ProviderID]
		if k != "custom" && k != "openai" && k != "google" && k != "dashscope" && k != "openrouter" {
			continue
		}
		for _, want := range []string{"tools", "thinking", "caching"} {
			has := false
			for _, cp := range m.Capabilities {
				if cp == want {
					has = true
					break
				}
			}
			if !has {
				m.Capabilities = append(m.Capabilities, want)
				change = true
			}
		}
	}
	if change {
		c.classified = true
	}
}

// classifyUnsetModels, yetenek/hız etiketi boş kalmış (özellikle keşifle eklenen)
// modelleri isim hiyerarşisine göre doldurur. Elle ayarlanmış etiketlere dokunmaz.
func (c *Config) classifyUnsetModels() bool {
	changed := false
	for i := range c.Models {
		m := &c.Models[i]
		// Keşifle eklenen satırların etiketi her açılışta tazelenir; elle
		// küratörlenmiş (price/source taşıyan) modellere dokunulmaz.
		discovered := strings.Contains(m.Notes, "Discovered from")
		if !discovered && m.Quality != "" && m.Speed != "" {
			continue
		}
		q, sp := ClassifyModel(m.ID + " " + m.DisplayName)
		if (discovered || m.Quality == "") && m.Quality != q {
			m.Quality = q
			changed = true
		}
		if (discovered || m.Speed == "") && m.Speed != sp {
			m.Speed = sp
			changed = true
		}
	}
	return changed
}

// ensureClaudeCode, Claude Code köprüsü sağlayıcısını ve model satırlarını
// eski yapılandırmalara ekler. Idempotenttir.
func (c *Config) ensureClaudeCode() {
	if _, ok := c.Provider("claudecode"); !ok {
		c.Providers = append(c.Providers, Provider{
			ID: "claudecode", Name: "Claude Code (abonelik)", Kind: "claudecode",
			BaseURL:   "http://127.0.0.1:8791/v1",
			AuthStyle: "none", AllowPrivate: true, Enabled: true,
			VerifiedAt: VerifiedAt, SourceURL: SourceClaudeCode,
			Notes: "Yerel köprü: resmî claude CLI'sini kullanıcının abonelik oturumuyla çalıştırır (token kopyalanmaz, araçlar kapalı). Veri Anthropic'e gider; yalnız kişisel/yerel kullanım içindir. Köprü servisi: llm-router-claude-bridge (127.0.0.1:8791).",
		})
	}
	existing := map[string]bool{}
	for _, m := range c.Models {
		if m.ProviderID == "claudecode" {
			existing[m.ID] = true
		}
	}
	for _, m := range []core.Model{
		{ID: "claudecode/sonnet", ProviderID: "claudecode", UpstreamID: "sonnet", DisplayName: "Claude Code · Sonnet", ContextWindow: 200_000, MaxOutput: 64_000, Capabilities: []string{core.CapText}, Quality: core.TierBalanced, Speed: "normal", Enabled: true, SourceURL: SourceClaudeCode, VerifiedAt: VerifiedAt, Notes: "Abonelik kotasından; yerel claude CLI köprüsü."},
		{ID: "claudecode/opus", ProviderID: "claudecode", UpstreamID: "opus", DisplayName: "Claude Code · Opus", ContextWindow: 200_000, MaxOutput: 64_000, Capabilities: []string{core.CapText}, Quality: core.TierBest, Speed: "normal", Enabled: true, SourceURL: SourceClaudeCode, VerifiedAt: VerifiedAt, Notes: "Abonelik kotasından; yerel claude CLI köprüsü."},
		{ID: "claudecode/haiku", ProviderID: "claudecode", UpstreamID: "haiku", DisplayName: "Claude Code · Haiku", ContextWindow: 200_000, MaxOutput: 32_000, Capabilities: []string{core.CapText}, Quality: core.TierEconomy, Speed: "fast", Enabled: true, SourceURL: SourceClaudeCode, VerifiedAt: VerifiedAt, Notes: "Abonelik kotasından; yerel claude CLI köprüsü."},
		{ID: "claudecode/fable", ProviderID: "claudecode", UpstreamID: "fable", DisplayName: "Claude Code · Fable", ContextWindow: 200_000, MaxOutput: 64_000, Capabilities: []string{core.CapText}, Quality: core.TierBest, Speed: "normal", Enabled: true, SourceURL: SourceClaudeCode, VerifiedAt: VerifiedAt, Notes: "Abonelik kotasından; yerel claude CLI köprüsü."},
		{ID: "claudecode/claude-fable-5-2", ProviderID: "claudecode", UpstreamID: "claude-fable-5-2", DisplayName: "Claude Code · Fable 5.2", ContextWindow: 200_000, MaxOutput: 64_000, Capabilities: []string{core.CapText}, Quality: core.TierBest, Speed: "normal", Enabled: true, SourceURL: SourceClaudeCode, VerifiedAt: VerifiedAt, Notes: "Abonelik kotasından; yerel claude CLI köprüsü."},
		{ID: "claudecode/claude-opus-5-5", ProviderID: "claudecode", UpstreamID: "claude-opus-5-5", DisplayName: "Claude Code · Opus 5.5", ContextWindow: 200_000, MaxOutput: 64_000, Capabilities: []string{core.CapText}, Quality: core.TierBest, Speed: "normal", Enabled: true, SourceURL: SourceClaudeCode, VerifiedAt: VerifiedAt, Notes: "Abonelik kotasından; yerel claude CLI köprüsü."},
		{ID: "claudecode/claude-sonnet-5-5", ProviderID: "claudecode", UpstreamID: "claude-sonnet-5-5", DisplayName: "Claude Code · Sonnet 5.5", ContextWindow: 200_000, MaxOutput: 64_000, Capabilities: []string{core.CapText}, Quality: core.TierBalanced, Speed: "normal", Enabled: true, SourceURL: SourceClaudeCode, VerifiedAt: VerifiedAt, Notes: "Abonelik kotasından; yerel claude CLI köprüsü."},
		{ID: "claudecode/claude-haiku-5-5", ProviderID: "claudecode", UpstreamID: "claude-haiku-5-5", DisplayName: "Claude Code · Haiku 5.5", ContextWindow: 200_000, MaxOutput: 64_000, Capabilities: []string{core.CapText}, Quality: core.TierEconomy, Speed: "fast", Enabled: true, SourceURL: SourceClaudeCode, VerifiedAt: VerifiedAt, Notes: "Abonelik kotasından; yerel claude CLI köprüsü."},
	} {
		if !existing[m.ID] {
			c.Models = append(c.Models, m)
		}
	}
}

// migrateLocalProvider replaces the retired Ollama provider with LM Studio.
// It is idempotent: once no provider has the old id, it does nothing.
func (c *Config) migrateLocalProvider() {
	ollamaIdx, lmIdx := -1, -1
	for i, p := range c.Providers {
		switch p.ID {
		case "ollama":
			ollamaIdx = i
		case "lmstudio":
			lmIdx = i
		}
	}
	if ollamaIdx < 0 {
		return
	}
	if lmIdx >= 0 {
		// LM Studio is already configured; drop the old provider.
		c.Providers = append(c.Providers[:ollamaIdx], c.Providers[ollamaIdx+1:]...)
	} else {
		p := &c.Providers[ollamaIdx]
		p.ID = "lmstudio"
		p.Kind = "lmstudio"
		p.Name = "LM Studio (local)"
		p.BaseURL = "http://127.0.0.1:1234/v1"
		p.OpenAIBaseURL = ""
		p.AnthropicBaseURL = ""
		p.AuthStyle = "none"
		p.EnvVar = ""
		p.AllowPrivate = true
		p.SourceURL = SourceLMStudio
		p.VerifiedAt = VerifiedAt
		p.Notes = "Local OpenAI-compatible server. Start the LM Studio server on port 1234; the connection test discovers its loaded models."
	}
	kept := c.Models[:0]
	var dropped []string
	for _, m := range c.Models {
		if m.ProviderID == "ollama" {
			dropped = append(dropped, m.ID) // LM Studio models are discovered from /v1/models
			continue
		}
		kept = append(kept, m)
	}
	c.Models = kept
	for _, id := range dropped {
		c.PruneModelRefs(id)
	}
}

// PruneModelRefs, kaldırılan bir modeli özel yönlendirmelerden ve kural
// zincirlerinden temizler. Kuralın birincil modeliyse ilk yedek birincil olur.
// Modelin çıkarıldığı özel yönlendirme adlarını döner.
func (c *Config) PruneModelRefs(id string) (routes []string) {
	for i := range c.Routing.Routes {
		r := &c.Routing.Routes[i]
		kept := make([]string, 0, len(r.Models))
		for _, m := range r.Models {
			if m != id {
				kept = append(kept, m)
			}
		}
		if len(kept) != len(r.Models) {
			routes = append(routes, r.Name)
		}
		r.Models = kept
	}
	for i := range c.Routing.Rules {
		rule := &c.Routing.Rules[i]
		if rule.Primary == id && len(rule.Fallbacks) > 0 {
			rule.Primary = rule.Fallbacks[0]
			rule.Fallbacks = rule.Fallbacks[1:]
		}
		kept := make([]string, 0, len(rule.Fallbacks))
		for _, f := range rule.Fallbacks {
			if f != id && f != rule.Primary {
				kept = append(kept, f)
			}
		}
		rule.Fallbacks = kept
	}
	return routes
}

// pruneDanglingRouteModels, katalogda olmayan modellere işaret eden özel
// yönlendirme girdilerini ve yinelenenleri temizler.
func (c *Config) pruneDanglingRouteModels() {
	have := make(map[string]bool, len(c.Models))
	for _, m := range c.Models {
		have[m.ID] = true
	}
	for i := range c.Routing.Routes {
		r := &c.Routing.Routes[i]
		seen := map[string]bool{}
		kept := make([]string, 0, len(r.Models))
		for _, id := range r.Models {
			if id == "" || !have[id] || seen[id] {
				continue
			}
			seen[id] = true
			kept = append(kept, id)
		}
		if len(kept) != len(r.Models) {
			r.Models = kept
			c.classified = true
		}
	}
}

func (c *Config) Validate() error {
	if c.AdminHost != "127.0.0.1" && c.AdminHost != "::1" && c.AdminHost != "localhost" {
		return errors.New("admin screen must listen on 127.0.0.1")
	}
	if c.APIHost != "127.0.0.1" && c.APIHost != "::1" && c.APIHost != "localhost" {
		return errors.New("api host must default to loopback; use sharing.mode for LAN")
	}
	// Sıkı denetimler ham girdide yapılır: Normalize bunları sessizce düzeltebilir.
	rawModels := map[string]bool{}
	for _, m := range c.Models {
		if m.ID != "" && rawModels[m.ID] {
			return fmt.Errorf("duplicate model %q", m.ID)
		}
		rawModels[m.ID] = true
	}
	for _, q := range c.Quotas {
		if q.ID == "" {
			return fmt.Errorf("quota %q has an empty id", q.Name)
		}
	}
	// Başvuru denetimleri Normalize edilmiş kopyada yapılır: Save zaten
	// Normalize eder; böylece göç/temizlik sonrası geçerli olan yapılandırma
	// askıda bir başvuru yüzünden reddedilmez.
	c = c.Clone()
	c.Normalize()
	providers := map[string]Provider{}
	for _, p := range c.Providers {
		if p.ID == "" {
			return errors.New("provider with empty id")
		}
		if _, ok := providers[p.ID]; ok {
			return fmt.Errorf("duplicate provider %q", p.ID)
		}
		if p.Enabled && p.BaseURL == "" {
			return fmt.Errorf("provider %q is enabled but has no base URL", p.ID)
		}
		if p.Kind != "lmstudio" && p.Kind != "custom" && p.BaseURL == "" {
			return fmt.Errorf("provider %q has no base URL", p.ID)
		}
		if p.EnvVar != "" && strings.ContainsAny(p.EnvVar, " \t\n") {
			return fmt.Errorf("provider %q env var is invalid", p.ID)
		}
		if !validSessionHeader(p.SessionHeader) {
			return fmt.Errorf("provider %q session header %q is invalid", p.ID, p.SessionHeader)
		}
		switch p.Billing {
		case "", "free", "subscription", "credit":
		default:
			return fmt.Errorf("provider %q billing %q is invalid (free, subscription, credit or empty)", p.ID, p.Billing)
		}
		providers[p.ID] = p
	}
	models := map[string]core.Model{}
	for _, m := range c.Models {
		if m.ID == "" || m.ProviderID == "" || m.UpstreamID == "" {
			return fmt.Errorf("model %q is incomplete", m.ID)
		}
		if _, ok := providers[m.ProviderID]; !ok {
			return fmt.Errorf("model %q references unknown provider %q", m.ID, m.ProviderID)
		}
		if m.ContextWindow < 0 {
			return fmt.Errorf("model %q has a negative context window", m.ID)
		}
		if m.Price.InputPerMTok < 0 || m.Price.OutputPerMTok < 0 ||
			m.Price.CacheReadPerMTok < 0 || m.Price.CacheWritePerMTok < 0 {
			return fmt.Errorf("model %q has a negative price", m.ID)
		}
		if m.SourceURL == "" || m.VerifiedAt == "" {
			return fmt.Errorf("model %q is missing source_url/verified_at", m.ID)
		}
		models[m.ID] = m
	}
	seen := map[string]bool{}
	for _, r := range c.Routing.Rules {
		if core.TierRank(r.Tier) < 0 {
			return fmt.Errorf("route %s/%s has unknown tier", r.Task, r.Tier)
		}
		if _, ok := models[r.Primary]; !ok {
			return fmt.Errorf("route %s/%s primary model %q is not in the catalog", r.Task, r.Tier, r.Primary)
		}
		for _, f := range r.Fallbacks {
			if _, ok := models[f]; !ok {
				return fmt.Errorf("route %s/%s fallback %q is not in the catalog", r.Task, r.Tier, f)
			}
		}
		k := r.Task + "/" + r.Tier
		if seen[k] {
			return fmt.Errorf("duplicate route %s", k)
		}
		seen[k] = true
	}
	if c.Budget.DailyUSD < 0 || c.Budget.MonthlyUSD < 0 || c.Budget.PerRequestUSD < 0 {
		return errors.New("budget values must not be negative")
	}
	quotaIDs := map[string]bool{}
	for _, q := range c.Quotas {
		if strings.TrimSpace(q.Name) == "" || len([]rune(q.Name)) > 80 {
			return errors.New("quota name is required (max 80 characters)")
		}
		if q.Group != "commandcode" && q.Group != "alibaba" && q.Group != "other" {
			return fmt.Errorf("quota %q has an unknown group", q.Name)
		}
		if q.Limit < 0 || q.Used < 0 {
			return fmt.Errorf("quota %q must not be negative", q.Name)
		}
		if q.ID != "" && quotaIDs[q.ID] {
			return fmt.Errorf("duplicate quota id %q", q.ID)
		}
		quotaIDs[q.ID] = true
	}
	routeNames := map[string]bool{}
	for _, r := range c.Routing.Routes {
		if !ValidRouteName(r.Name) {
			return fmt.Errorf("route name %q is invalid (letters, digits, . _ - only, max 40)", r.Name)
		}
		if routeNames[r.Name] {
			return fmt.Errorf("duplicate route %q", r.Name)
		}
		routeNames[r.Name] = true
		seenModel := map[string]bool{}
		for _, id := range r.Models {
			if id == "" {
				return fmt.Errorf("route %q has an empty model", r.Name)
			}
			if _, ok := models[id]; !ok {
				return fmt.Errorf("route %q references model %q that is not in the catalog", r.Name, id)
			}
			if seenModel[id] {
				return fmt.Errorf("route %q repeats model %q", r.Name, id)
			}
			seenModel[id] = true
		}
	}
	if n := c.Routing.ExplicitFallbackRoute; n != "" && !routeNames[n] {
		return fmt.Errorf("explicit_fallback_route: %q adlı yönlendirme yok", n)
	}
	if n := c.Routing.BackgroundRoute; n != "" && !routeNames[n] {
		return fmt.Errorf("background_route: %q adlı yönlendirme yok", n)
	}
	return nil
}

// ClearDanglingRoutes, var olmayan yönlendirmeyi gösteren explicit_fallback_route ve
// background_route değerlerini boşaltır; temizlenenleri "alan=ad" olarak döner.
func (c *Config) ClearDanglingRoutes() []string {
	var gone []string
	clear := func(field string, v *string) {
		if _, ok := c.CustomRoute(*v); *v != "" && !ok {
			gone = append(gone, field+"="+*v)
			*v = ""
		}
	}
	clear("explicit_fallback_route", &c.Routing.ExplicitFallbackRoute)
	clear("background_route", &c.Routing.BackgroundRoute)
	return gone
}

// validSessionHeader, boş ya da kimlik/taşıma başlıklarını ezmeyen, en çok 64
// karakterlik geçerli bir HTTP başlık adını kabul eder.
func validSessionHeader(s string) bool {
	low := strings.ToLower(s)
	switch low {
	case "host", "content-type", "content-length", "cookie", "set-cookie", "connection",
		"transfer-encoding", "upgrade", "te", "trailer", "user-agent", "accept":
		return false
	}
	if len(s) > 64 || strings.HasPrefix(low, "proxy-") || strings.HasPrefix(low, "accept-") {
		return false
	}
	for _, w := range []string{"api-key", "apikey", "token", "secret", "auth"} {
		if strings.Contains(low, w) {
			return false
		}
	}
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
			strings.ContainsRune("!#$%&'*+-.^_`|~", r) {
			continue
		}
		return false
	}
	return true
}

// ValidRouteName, API'de model alanına yazılacak yönlendirme adını doğrular.
func ValidRouteName(s string) bool {
	if s == "" || len([]rune(s)) > 40 {
		return false
	}
	if strings.TrimSpace(s) != s {
		return false
	}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			continue
		}
		switch r {
		case ' ', '.', '_', '-', '·', '&':
		default:
			return false
		}
	}
	return true
}

func (c *Config) Provider(id string) (Provider, bool) {
	for _, p := range c.Providers {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}

func (c *Config) Model(id string) (core.Model, bool) {
	for _, m := range c.Models {
		if m.ID == id {
			return m, true
		}
	}
	return core.Model{}, false
}

// CustomRoute, kullanıcı tanımlı yönlendirmeyi adıyla bulur.
func (c *Config) CustomRoute(name string) (CustomRoute, bool) {
	for _, r := range c.Routing.Routes {
		if r.Name == name {
			return r, true
		}
	}
	return CustomRoute{}, false
}

func (c *Config) Rule(task, tier string) (RouteRule, bool) {
	for _, r := range c.Routing.Rules {
		if r.Task == task && r.Tier == tier {
			return r, true
		}
	}
	return RouteRule{}, false
}

// ResolveBase returns the upstream base URL and wire format for a provider,
// choosing the provider's Anthropic-compatible or OpenAI-compatible endpoint
// when available instead of translating.
func (p Provider) ResolveBase(inbound string) (base, format string) {
	switch p.Kind {
	case "anthropic":
		base = p.BaseURL
		if inbound == core.FormatOpenAI || inbound == core.FormatResponses {
			if p.OpenAIBaseURL != "" {
				return p.OpenAIBaseURL, core.FormatOpenAI
			}
			return p.BaseURL, core.FormatAnthropic
		}
		return base, core.FormatAnthropic
	case "custom":
		if p.AnthropicBaseURL != "" && inbound == core.FormatAnthropic {
			return p.AnthropicBaseURL, core.FormatAnthropic
		}
		if p.OpenAIBaseURL != "" {
			return p.OpenAIBaseURL, core.FormatOpenAI
		}
		if p.AnthroStyle() {
			return p.BaseURL, core.FormatAnthropic
		}
		return p.BaseURL, core.FormatOpenAI
	default:
		return p.BaseURL, core.FormatOpenAI
	}
}

func (p Provider) AnthroStyle() bool {
	return p.AuthStyle == "x-api-key"
}

func (c *Config) APIBaseURL() string {
	return fmt.Sprintf("http://%s:%d", hostForURL(c.APIHost), c.APIPort)
}

func (c *Config) AdminBaseURL() string {
	return fmt.Sprintf("http://%s:%d", hostForURL(c.AdminHost), c.AdminPort)
}

func hostForURL(h string) string {
	if strings.Contains(h, ":") && !strings.HasPrefix(h, "[") {
		return "[" + h + "]"
	}
	return h
}
