// Package core contains the format-independent request, usage and pricing
// types shared by every adapter. Nothing in this package talks to the network.
package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"
	"time"
)

// Inbound format names.
const (
	FormatOpenAI    = "openai"
	FormatAnthropic = "anthropic"
	FormatResponses = "openai-responses"
	FormatGemini    = "gemini"
)

// Task types. These are deliberately a small, closed set: the router is rule
// based and must never invent a task on its own.
const (
	TaskDefault      = "default"
	TaskBackground   = "background"
	TaskDeepThinking = "deep"
	TaskLongContext  = "long_context"
	TaskWebSearch    = "web_search"
)

var Tasks = []string{TaskDefault, TaskBackground, TaskDeepThinking, TaskLongContext, TaskWebSearch}

// Quality tiers, in ascending order.
const (
	TierEconomy  = "ekonomik"
	TierBalanced = "dengeli"
	TierBest     = "en-iyi"
)

var Tiers = []string{TierEconomy, TierBalanced, TierBest}

func TierRank(t string) int {
	switch t {
	case TierEconomy:
		return 0
	case TierBalanced:
		return 1
	case TierBest:
		return 2
	}
	return -1
}

func QualityRank(q string) int { return TierRank(q) }

// Usage is normalised so that input tokens never include cache reads or cache
// writes. Providers report the three buckets differently; adapters normalise.
type Usage struct {
	InputTokens      int64 `json:"input_tokens"`
	OutputTokens     int64 `json:"output_tokens"`
	CacheWriteTokens int64 `json:"cache_write_tokens"`
	CacheReadTokens  int64 `json:"cache_read_tokens"`
	ReasoningTokens  int64 `json:"reasoning_tokens,omitempty"`
	// Raw is the provider's unmodified usage object. It is kept in memory for
	// the request record, never in the metadata-only default log.
	Raw map[string]any `json:"raw,omitempty"`
}

func (u Usage) TotalInput() int64 {
	return u.InputTokens + u.CacheWriteTokens + u.CacheReadTokens
}

func (u Usage) Total() int64 { return u.TotalInput() + u.OutputTokens }

// PriceTier applies to the whole request when total input tokens are at most
// UpTo. Tiers are sorted ascending by UpTo; UpTo == 0 means "no limit".
type PriceTier struct {
	UpTo              int64   `json:"up_to_tokens"`
	InputPerMTok      float64 `json:"input_per_mtok"`
	OutputPerMTok     float64 `json:"output_per_mtok"`
	CacheWritePerMTok float64 `json:"cache_write_per_mtok"`
	CacheReadPerMTok  float64 `json:"cache_read_per_mtok"`
}

// TimeWindow applies a multiplier for requests started inside [Start,End) in
// the given IANA timezone. Windows may cross midnight when Start > End.
type TimeWindow struct {
	Start      string  `json:"start"` // HH:MM
	End        string  `json:"end"`   // HH:MM
	TZ         string  `json:"tz"`
	Multiplier float64 `json:"multiplier"`
}

type Price struct {
	InputPerMTok      float64      `json:"input_per_mtok"`
	OutputPerMTok     float64      `json:"output_per_mtok"`
	CacheWritePerMTok float64      `json:"cache_write_per_mtok"`
	CacheReadPerMTok  float64      `json:"cache_read_per_mtok"`
	CacheTTLSeconds   int          `json:"cache_ttl_seconds,omitempty"`
	MinCacheTokens    int          `json:"min_cache_tokens,omitempty"`
	Tiers             []PriceTier  `json:"tiers,omitempty"`
	TimeWindows       []TimeWindow `json:"time_windows,omitempty"`
}

type Rates struct {
	InputPerMTok      float64 `json:"input_per_mtok"`
	OutputPerMTok     float64 `json:"output_per_mtok"`
	CacheWritePerMTok float64 `json:"cache_write_per_mtok"`
	CacheReadPerMTok  float64 `json:"cache_read_per_mtok"`
	Multiplier        float64 `json:"multiplier"`
	TierUpTo          int64   `json:"tier_up_to,omitempty"`
}

// RatesFor picks the tier and time window that apply at the given moment.
func (p Price) RatesFor(inputTokens int64, at time.Time) Rates {
	r := Rates{
		InputPerMTok:      p.InputPerMTok,
		OutputPerMTok:     p.OutputPerMTok,
		CacheWritePerMTok: p.CacheWritePerMTok,
		CacheReadPerMTok:  p.CacheReadPerMTok,
		Multiplier:        1,
	}
	tiers := append([]PriceTier(nil), p.Tiers...)
	sort.Slice(tiers, func(i, j int) bool {
		if tiers[i].UpTo == 0 {
			return false
		}
		if tiers[j].UpTo == 0 {
			return true
		}
		return tiers[i].UpTo < tiers[j].UpTo
	})
	for _, t := range tiers {
		if t.UpTo == 0 || inputTokens <= t.UpTo {
			r.InputPerMTok = t.InputPerMTok
			r.OutputPerMTok = t.OutputPerMTok
			r.CacheWritePerMTok = t.CacheWritePerMTok
			r.CacheReadPerMTok = t.CacheReadPerMTok
			r.TierUpTo = t.UpTo
			break
		}
	}
	for _, w := range p.TimeWindows {
		if w.Multiplier <= 0 {
			continue
		}
		if inWindow(at, w) {
			r.Multiplier = w.Multiplier
			break
		}
	}
	return r
}

func inWindow(at time.Time, w TimeWindow) bool {
	loc := time.UTC
	if w.TZ != "" {
		if l, err := time.LoadLocation(w.TZ); err == nil {
			loc = l
		}
	}
	t := at.In(loc)
	cur := t.Hour()*60 + t.Minute()
	sh, sm, ok1 := parseHM(w.Start)
	eh, em, ok2 := parseHM(w.End)
	if !ok1 || !ok2 {
		return false
	}
	start := sh*60 + sm
	end := eh*60 + em
	if start == end {
		return true
	}
	if start < end {
		return cur >= start && cur < end
	}
	return cur >= start || cur < end
}

func parseHM(s string) (int, int, bool) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 2 {
		return 0, 0, false
	}
	h, m := atoi(parts[0]), atoi(parts[1])
	if h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, false
	}
	return h, m, true
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return -1
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// Cost is the itemised, provider-usage-derived amount in USD.
type Cost struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheWrite float64 `json:"cache_write"`
	CacheRead  float64 `json:"cache_read"`
	Total      float64 `json:"total"`
	Currency   string  `json:"currency"`
	Estimated  bool    `json:"estimated,omitempty"`
}

func ComputeCost(p Price, u Usage, at time.Time) Cost {
	r := p.RatesFor(u.TotalInput(), at)
	c := Cost{Currency: "USD"}
	c.Input = float64(u.InputTokens) / 1e6 * r.InputPerMTok * r.Multiplier
	c.Output = float64(u.OutputTokens) / 1e6 * r.OutputPerMTok * r.Multiplier
	c.CacheWrite = float64(u.CacheWriteTokens) / 1e6 * r.CacheWritePerMTok * r.Multiplier
	c.CacheRead = float64(u.CacheReadTokens) / 1e6 * r.CacheReadPerMTok * r.Multiplier
	c.Total = c.Input + c.Output + c.CacheWrite + c.CacheRead
	return c
}

func roundUSD(v float64) float64 {
	// Micro-dollar precision is enough for a single request and keeps the
	// arithmetic deterministic across platforms.
	if v == 0 {
		return 0
	}
	return float64(int64(v*1e6+0.5)) / 1e6
}

// Capabilities used by hard filters.
const (
	CapText     = "text"
	CapVision   = "vision"
	CapTools    = "tools"
	CapThinking = "thinking"
	CapCaching  = "caching"
	CapJSON     = "json"
	CapLong     = "long_context"
	// Girdi ortamı yetenekleri: model bu türde içeriği okuyabiliyor.
	CapAudio = "audio"
	CapVideo = "video"
	CapPDF   = "pdf" // belge/PDF girdisi ("document", "file", "input_file" parçaları)
)

// MediaCaps, görsel dışındaki girdi ortamı yeteneklerinin listesidir.
var MediaCaps = []string{CapAudio, CapVideo, CapPDF}

// Model is one routable model, including its price row and provenance.
type Model struct {
	ID            string   `json:"id"` // provider/upstream
	ProviderID    string   `json:"provider_id"`
	UpstreamID    string   `json:"upstream_id"`
	DisplayName   string   `json:"display_name"`
	ContextWindow int64    `json:"context_window"`
	MaxOutput     int64    `json:"max_output"`
	Capabilities  []string `json:"capabilities"`
	Quality       string   `json:"quality"`
	Speed         string   `json:"speed"` // fast | normal | slow
	Price         Price    `json:"price"`
	Enabled       bool     `json:"enabled"`
	// AutoDisabled: sağlık kontrolü tarafından kapatıldı (elle kapatmadan ayrı).
	AutoDisabled bool   `json:"auto_disabled,omitempty"`
	SourceURL    string `json:"source_url"`
	VerifiedAt   string `json:"verified_at"`
	Notes        string `json:"notes,omitempty"`
	// Hidden: kullanıcı yönlendirme sayfasında gizledi. Gizli model her zaman kapalıdır
	// (Enabled=false); katalogda kalır, keşif geri eklemez, geri getirilince açılır.
	Hidden bool `json:"hidden,omitempty"`
	// Free: kullanıcı modeli "ücretsiz" işaretledi; yerel sağlayıcı dışında maliyet sınıfı
	// ücretsiz sayılır (router.CostClass). false "otomatik" demektir, "paralı" değil.
	Free bool `json:"free,omitempty"`
}

func (m Model) HasCap(c string) bool {
	for _, x := range m.Capabilities {
		if x == c {
			return true
		}
	}
	return false
}

func (m Model) StaleAt(now time.Time, maxAge time.Duration) bool {
	t, err := time.Parse(time.RFC3339, m.VerifiedAt)
	if err != nil {
		t, err = time.Parse("2006-01-02", m.VerifiedAt)
		if err != nil {
			return true
		}
	}
	return now.Sub(t) > maxAge
}

// Server is the upstream endpoint selected for a model.
type Server struct {
	ProviderID   string
	ModelID      string
	Upstream     string
	BaseURL      string
	Format       string // wire format used upstream
	APIKeyEnv    string
	AllowPrivate bool
	Kind         string
	ExtraHeaders map[string]string
	Servers      []string // OpenRouter sub-provider allowlist
}

// ChatRequest is the minimum parsed view of an inbound request. Raw always
// holds the original bytes; translations must preserve the fields represented
// here and the adapters preserve everything else they can.
type ChatRequest struct {
	Format      string
	Model       string
	Stream      bool
	System      string
	Messages    []Message
	Tools       []Tool
	MaxTokens   int64
	Temperature *float64
	// Raw is the original body (never mutated).
	Raw []byte
	// SessionHint, TaskHint, TierHint, ModelHint come from headers only.
	SessionHint string
	TaskHint    string
	TierHint    string
	ModelHint   string
	// Needs holds capability requirements derived from content.
	Needs []string
	// Manual is true when the caller explicitly named a concrete model.
	Manual bool
	// ImageCount and ToolCount support capability checks.
	ImageCount int
	ToolCount  int
	// Rough input token estimate (Unicode runes / 4 plus tool JSON).
	EstTokens int64
	// CachePossible is false when the body carries no cache markers and the
	// model does not support automatic caching.
	HasCacheMarkers bool
	// Warnings records parameters that a translation could not carry. They
	// are surfaced to the caller; nothing is dropped silently.
	Warnings []string
	// EffortHint is the provider thinking/reasoning effort requested by the
	// caller, if any.
	EffortHint string
	// UserID is the client-supplied stable user/session hint (OpenAI user,
	// Anthropic metadata.user_id).
	UserID string
}

// ConversationKey, isteğin ait olduğu konuşmanın kararlı kimliğidir: istemcinin
// oturum ipucu, yoksa sistem metni + ilk kullanıcı mesajının özeti, o da yoksa
// UserID (çoğu istemci her sohbette aynı değeri yollar, bu yüzden en sonda).
func ConversationKey(p *ChatRequest) string {
	if p.SessionHint != "" {
		return p.SessionHint
	}
	var first strings.Builder
	for _, m := range p.Messages {
		if m.Role != "user" {
			continue
		}
		for _, c := range m.Content {
			if c.Type == "text" {
				first.WriteString(c.Text)
			}
		}
		break
	}
	if p.System == "" && first.Len() == 0 {
		return p.UserID
	}
	sum := sha256.Sum256([]byte(p.System + "\x00" + first.String()))
	return "auto-" + hex.EncodeToString(sum[:])[:24]
}

type Message struct {
	Role    string
	Content []Content
	// ToolCalls and ToolCallID are kept for translation round-trips.
	ToolCalls  []ToolCall
	ToolCallID string
	Name       string
}

type Content struct {
	Type         string // text, image, tool_use, tool_result, thinking, redacted_thinking
	Text         string
	ImageURL     string
	ImageB64     string
	MediaType    string
	ToolCallID   string
	ToolName     string
	ToolInput    json.RawMessage
	ToolResult   json.RawMessage
	Thinking     string
	Signature    string
	CacheControl map[string]any
	Raw          json.RawMessage
}

type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema,omitempty"`
}

type ToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// Decision is the complete, auditable routing result.
type Decision struct {
	RequestID  string `json:"request_id"`
	SessionID  string `json:"session_id"`
	Task       string `json:"task"`
	Tier       string `json:"tier"`
	Effort     string `json:"effort"`
	Rule       string `json:"rule"`
	Reason     string `json:"reason"`
	Provider   string `json:"provider"`
	ModelID    string `json:"model_id"`
	UpstreamID string `json:"upstream_id"`
	Format     string `json:"upstream_format"`
	Server     string `json:"server,omitempty"`
	Manual     bool   `json:"manual"`
	Pinned     bool   `json:"pinned"`
	// Candidates is the ordered fallback chain, selected first.
	Candidates []Candidate `json:"candidates"`
	// Estimated cold/warm cost range for the selected model.
	Estimate Estimate `json:"estimate"`
	// Warnings are visible in the UI and, for API callers, response headers.
	Warnings []string `json:"warnings,omitempty"`
	// CacheBreakRisk is set when this decision changes model mid-session.
	CacheBreakRisk *CacheBreak `json:"cache_break_risk,omitempty"`
	// SilentFailover: özel yönlendirmede "Hata olursa sonrakine geç" modu; her sağlayıcı
	// hatası sessizce sıradaki modele geçer, istemci sağlayıcı hata metnini görmez.
	SilentFailover bool `json:"silent_failover,omitempty"`
	// Rejected, elenen adayların "kimlik: neden" listesi (kısa 503 nedeni için).
	Rejected []string `json:"-"`
}

type Candidate struct {
	ModelID    string `json:"model_id"`
	Provider   string `json:"provider"`
	UpstreamID string `json:"upstream_id"`
	Format     string `json:"format"`
	BaseURL    string `json:"-"`
	Effort     string `json:"effort"`
}

type Estimate struct {
	ColdUSD      float64 `json:"cold_usd"`
	WarmUSD      float64 `json:"warm_usd"`
	InputTokens  int64   `json:"input_tokens"`
	OutputTokens int64   `json:"output_tokens"`
	Basis        string  `json:"basis"`
}

type CacheBreak struct {
	PreviousModel string  `json:"previous_model"`
	LostTokens    int64   `json:"lost_tokens"`
	EstimatedUSD  float64 `json:"estimated_usd"`
}

// RequestRecord is what the metadata-only log retains.
type RequestRecord struct {
	ID            string    `json:"id"`
	TS            time.Time `json:"ts"`
	SessionID     string    `json:"session_id"`
	PersonID      string    `json:"person_id"`
	PersonName    string    `json:"person_name"`
	AppID         string    `json:"app_id,omitempty"`
	Source        string    `json:"source"` // local | network | internet
	InboundFormat string    `json:"inbound_format"`
	Task          string    `json:"task"`
	Tier          string    `json:"tier"`
	Effort        string    `json:"effort"`
	Provider      string    `json:"provider"`
	Model         string    `json:"model"`
	UpstreamModel string    `json:"upstream_model"`
	Server        string    `json:"server,omitempty"`
	Rule          string    `json:"rule"`
	Reason        string    `json:"reason"`
	Manual        bool      `json:"manual"`
	Status        string    `json:"status"` // ok | error | refused | budget | rate_limited | cancelled
	HTTPStatus    int       `json:"http_status"`
	Usage         Usage     `json:"usage"`
	Cost          Cost      `json:"cost"`
	DurationMS    int64     `json:"duration_ms"`
	CacheHit      bool      `json:"cache_hit"`
	Stream        bool      `json:"stream"`
	Attempts      int       `json:"attempts"`
	EstimateUSD   float64   `json:"estimate_usd"`
	BaselineUSD   float64   `json:"baseline_usd"`
	Error         string    `json:"error,omitempty"`
	// Content is only present when the owner explicitly opted in for this
	// session; guests never have content stored.
	ContentStored bool `json:"content_stored"`
}
