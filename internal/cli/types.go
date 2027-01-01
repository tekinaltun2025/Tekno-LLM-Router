package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Bu dosya, yönetim API'sinin yalnız CLI'nin çizdiği alanlarını taşıyan küçük
// tipleri içerir. Sunucu iç paketleri içe aktarılmaz; böylece istemci sunucu
// sürümünden bağımsız derlenir ve bilinmeyen alanlar sessizce yok sayılır.

// Me, GET /admin/api/me yanıtıdır.
type Me struct {
	Authenticated   bool   `json:"authenticated"`
	CSRF            string `json:"csrf"`
	Version         string `json:"version"`
	Language        string `json:"language"`
	Theme           string `json:"theme"`
	UIMode          string `json:"ui_mode"`
	APIBase         string `json:"api_base"`
	AdminBase       string `json:"admin_base"`
	ConfigPath      string `json:"config_path"`
	DataDir         string `json:"data_dir"`
	ConsentAccepted bool   `json:"consent_accepted"`
	Edition         string `json:"edition"`        // sunucunun paketi (eski sunucuda boş)
	SetupRequired   bool   `json:"setup_required"` // yönetim parolası henüz belirlenmemiş (eski sunucuda false)
}

// Totals, bir dönemin toplamlarıdır (bugün / bu ay).
type Totals struct {
	Requests    int64   `json:"requests"`
	OK          int64   `json:"ok"`
	Errors      int64   `json:"errors"`
	CostUSD     float64 `json:"cost_usd"`
	BaselineUSD float64 `json:"baseline_usd"`
	Tokens      int64   `json:"tokens"`
	CacheRead   int64   `json:"cache_read_tokens"`
	AvgMS       float64 `json:"avg_duration_ms"`
}

// DayPoint, günlük ya da aylık seride bir noktadır (Day: YYYY-MM-DD ya da YYYY-MM).
type DayPoint struct {
	Day      string  `json:"day"`
	CostUSD  float64 `json:"cost_usd"`
	Requests int64   `json:"requests"`
	Tokens   int64   `json:"tokens"`
	Errors   int64   `json:"errors"`
}

// StatRow, gruplanmış istatistik satırıdır (model / sağlayıcı / anahtar).
type StatRow struct {
	Key       string  `json:"key"`
	Requests  int64   `json:"requests"`
	CostUSD   float64 `json:"cost_usd"`
	Tokens    int64   `json:"tokens"`
	CacheRead int64   `json:"cache_read_tokens"`
	Errors    int64   `json:"errors"`
}

// HealthRow, bir modelin sağlık durumudur.
type HealthRow struct {
	ModelID       string    `json:"model_id"`
	Failures      int       `json:"consecutive_failures"`
	DisabledUntil time.Time `json:"disabled_until"`
	LastError     string    `json:"last_error"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// SharingInfo, genel bakıştaki paylaşım özetidir.
type SharingInfo struct {
	Mode string `json:"mode"`
	Open bool   `json:"open"`
	TLS  bool   `json:"tls"`
}

// Overview, GET /admin/api/overview yanıtıdır.
type Overview struct {
	Version        string            `json:"version"`
	Started        time.Time         `json:"started"`
	Language       string            `json:"language"`
	Today          Totals            `json:"today"`
	Month          Totals            `json:"month"`
	Health         []HealthRow       `json:"health"`
	People         int               `json:"people"`
	PeopleTotal    int               `json:"people_total"`
	PeoplePaused   int               `json:"people_paused"`
	DailySeries    []DayPoint        `json:"daily_series"`
	MonthlySeries  []DayPoint        `json:"monthly_series"`
	ProvidersMonth []StatRow         `json:"providers_month"`
	ModelsMonth    []StatRow         `json:"models_month"`
	PersonsMonth   []StatRow         `json:"persons_month"`
	CacheRatio     float64           `json:"cache_ratio"`
	CacheSamples   int64             `json:"cache_samples"`
	URLs           map[string]string `json:"urls"`
	Sharing        SharingInfo       `json:"sharing"`
	SharingError   string            `json:"sharing_error"`
	Recent         []RequestRecord   `json:"recent"`
}

// PersonUsage, bir anahtarın bugünkü/aylık sayaçlarıdır.
type PersonUsage struct {
	RequestsDay   int64 `json:"requests_day"`
	RequestsMonth int64 `json:"requests_month"`
	TokensDay     int64 `json:"tokens_day"`
	TokensMonth   int64 `json:"tokens_month"`
}

// Person, bir API anahtarı sahibidir (kişi ya da uygulama).
type Person struct {
	ID              string      `json:"id"`
	Name            string      `json:"name"`
	Kind            string      `json:"kind"`
	KeyPrefix       string      `json:"key_prefix"`
	DailyRequests   int64       `json:"daily_requests"`
	MonthlyRequests int64       `json:"monthly_requests"`
	DailyTokens     int64       `json:"daily_tokens"`
	MonthlyTokens   int64       `json:"monthly_tokens"`
	ExpiresAt       time.Time   `json:"expires_at"`
	Disabled        bool        `json:"disabled"`
	Deleted         bool        `json:"deleted"`
	CreatedAt       time.Time   `json:"created_at"`
	LastUsed        time.Time   `json:"last_used"`
	Usage           PersonUsage `json:"usage"`
	KeyStored       bool        `json:"key_stored"`
}

// Usage ve Cost, istek kaydının token ve maliyet alanlarıdır.
type Usage struct {
	InputTokens      int64 `json:"input_tokens"`
	OutputTokens     int64 `json:"output_tokens"`
	CacheWriteTokens int64 `json:"cache_write_tokens"`
	CacheReadTokens  int64 `json:"cache_read_tokens"`
	ReasoningTokens  int64 `json:"reasoning_tokens"`
}

// Total, kayıttaki tüm token türlerinin toplamıdır.
func (u Usage) Total() int64 {
	return u.InputTokens + u.OutputTokens + u.CacheWriteTokens + u.CacheReadTokens
}

type Cost struct {
	Total     float64 `json:"total"`
	Estimated bool    `json:"estimated"`
}

// RequestRecord, tek bir istek kaydıdır.
type RequestRecord struct {
	ID            string    `json:"id"`
	TS            time.Time `json:"ts"`
	SessionID     string    `json:"session_id"`
	PersonID      string    `json:"person_id"`
	PersonName    string    `json:"person_name"`
	Source        string    `json:"source"`
	InboundFormat string    `json:"inbound_format"`
	Task          string    `json:"task"`
	Tier          string    `json:"tier"`
	Effort        string    `json:"effort"`
	Provider      string    `json:"provider"`
	Model         string    `json:"model"`
	UpstreamModel string    `json:"upstream_model"`
	Rule          string    `json:"rule"`
	Reason        string    `json:"reason"`
	Manual        bool      `json:"manual"`
	Status        string    `json:"status"`
	HTTPStatus    int       `json:"http_status"`
	Usage         Usage     `json:"usage"`
	Cost          Cost      `json:"cost"`
	DurationMS    int64     `json:"duration_ms"`
	CacheHit      bool      `json:"cache_hit"`
	Stream        bool      `json:"stream"`
	Attempts      int       `json:"attempts"`
	Error         string    `json:"error"`
}

// Attempt, bir isteğin tek upstream denemesidir. Sunucu bu yapıyı JSON etiketi
// olmadan yazar (alan adları Go biçiminde); encoding/json büyük/küçük harfe
// bakmadan eşler.
type Attempt struct {
	RequestID  string
	TS         time.Time
	Provider   string
	Model      string
	Server     string
	OK         bool
	HTTPStatus int
	ErrorClass string
	Error      string
	Usage      Usage
	Cost       float64
	DurationMS int64
}

// RequestDetail, GET /admin/api/requests/{id} yanıtıdır.
type RequestDetail struct {
	Request          RequestRecord `json:"request"`
	Attempts         []Attempt     `json:"attempts"`
	ContentAvailable bool          `json:"content_available"`
}

// RequestQuery, istek listesi süzgecidir (boş alan = süzme yok).
type RequestQuery struct {
	Limit    int
	Days     int
	Person   string
	Provider string
	Model    string
	Task     string
	Session  string
}

// ProviderView, GET /admin/api/providers satırıdır. Provider ham haritadır:
// sunucuya geri yazılırken bilinmeyen alanlar kaybolmasın.
type ProviderView struct {
	Provider   map[string]any `json:"provider"`
	KeyPresent bool           `json:"key_present"`
	KeySource  string         `json:"key_source"`
	KeyHint    string         `json:"key_hint"`
	EnvSet     bool           `json:"env_set"`
	Approved   bool           `json:"approved"`
}

func (p ProviderView) ID() string      { return Str(p.Provider["id"]) }
func (p ProviderView) Name() string    { return Str(p.Provider["name"]) }
func (p ProviderView) Kind() string    { return Str(p.Provider["kind"]) }
func (p ProviderView) Enabled() bool   { return Bool(p.Provider["enabled"]) }
func (p ProviderView) AuthNone() bool  { return Str(p.Provider["auth_style"]) == "none" }
func (p ProviderView) IsCustom() bool  { return p.Kind() == "custom" }
func (p ProviderView) BaseURL() string { return Str(p.Provider["base_url"]) }

// Subscription, "Ücretli abonelik" bayrağıdır (elle ayarlanan alan).
func (p ProviderView) Subscription() bool { return Bool(p.Provider["subscription"]) }

// IsSubscription, web'deki isSubscription ile aynıdır: Claude Code köprüsü her zaman abonelik sayılır.
func (p ProviderView) IsSubscription() bool { return p.Subscription() || p.Kind() == "claudecode" }

// Billing, sağlayıcının ücret türüdür: "" (otomatik), "free", "subscription" ya da "credit".
func (p ProviderView) Billing() string { return Str(p.Provider["billing"]) }

// NoAutoAdd, denetimin ve sınamanın bu sağlayıcıya yeni model eklemediğini söyler.
func (p ProviderView) NoAutoAdd() bool { return Bool(p.Provider["no_auto_add"]) }

// SessionHeader, konuşma kimliğinin yazılacağı istek başlığıdır (boş = yok).
func (p ProviderView) SessionHeader() string { return Str(p.Provider["session_header"]) }

// Plan, ücret türünün gösterilecek adıdır; belirtilmemiş ve abonelik değilse "".
func (p ProviderView) Plan(tr Translator) string {
	switch b := p.Billing(); {
	case b != "":
		return tr.T("plan_" + b)
	case p.IsSubscription():
		return tr.T("plan_subscription")
	}
	return ""
}

// ParkReason, sağlık kaydındaki hata sınıfını düz sözle verir (tanınmıyorsa ham metin).
func ParkReason(tr Translator, lastError string) string {
	class, _, _ := strings.Cut(lastError, ":")
	switch class {
	case "quota":
		return tr.T("park_quota")
	case "balance":
		return tr.T("park_balance")
	case "rate":
		return tr.T("park_rate")
	}
	return strings.Join(strings.Fields(lastError), " ") // tek satır: ekran satır sayısı buna bağlı
}

// KeyOptional: anahtarsız ama isteğe bağlı anahtar kabul eden sağlayıcı (LM Studio;
// ağdaki Magnitude gibi sunucular Bearer anahtarı ister).
func (p ProviderView) KeyOptional() bool { return p.AuthNone() && p.Kind() == "lmstudio" }

// KeyLabel, anahtar kaynağını kullanıcıya gösterilecek biçimde verir: ham "stored"
// çevrilir, "env:DEĞİŞKEN" ve "missing" gibi diğer değerler olduğu gibi kalır.
func (p ProviderView) KeyLabel(tr Translator) string {
	if p.KeySource == "stored" {
		return tr.T("key_src_stored")
	}
	return p.KeySource
}

// TestResult, sağlayıcı bağlantı sınamasının sonucudur.
type TestResult struct {
	OK          bool   `json:"ok"`
	Error       string `json:"error"`
	LatencyMS   int64  `json:"latency_ms"`
	ModelsAdded int    `json:"models_added"`
}

// DiscoverResult, model keşfinin sonucudur.
type DiscoverResult struct {
	Added   int `json:"added"`
	Skipped int `json:"skipped"`
	Total   int `json:"total"`
}

// Model, kataloğdaki bir model (ham harita; geri yazımda alan kaybı olmasın).
type Model map[string]any

func (m Model) ID() string         { return Str(m["id"]) }
func (m Model) ProviderID() string { return Str(m["provider_id"]) }
func (m Model) Name() string       { return Str(m["display_name"]) }
func (m Model) Quality() string    { return Str(m["quality"]) }
func (m Model) Enabled() bool      { return Bool(m["enabled"]) }
func (m Model) AutoDisabled() bool { return Bool(m["auto_disabled"]) }

// Hidden, modelin "Gizlenenler" listesinde olduğunu söyler (kapalıdır ve yönlendirmelerde yoktur).
func (m Model) Hidden() bool { return Bool(m["hidden"]) }

// Free, kullanıcının modeli "ücretsiz" işaretlediğini söyler.
func (m Model) Free() bool { return Bool(m["free"]) }

// Route, özel bir yönlendirmedir.
type Route struct {
	Name   string   `json:"name"`
	Models []string `json:"models"`
	Mode   string   `json:"mode"`
	Prompt string   `json:"prompt"`
	// FreeOnly: yalnız ücretsiz ve yerel modeller kullanılır.
	FreeOnly bool `json:"free_only"`
}

// RoutingInfo, GET /admin/api/routing yanıtıdır. Routing ham haritadır (tamamı
// PUT ile geri yazılabilsin); Routes ve DefaultTier ondan çıkarılmış kısımlardır.
type RoutingInfo struct {
	Routing     map[string]any
	Routes      []Route
	DefaultTier string
}

// SharingStatus, GET /admin/api/sharing özetidir.
type SharingStatus struct {
	Mode         string
	Open         bool
	ActivePeople int
}

// CreatedPerson, yeni anahtar oluşturma yanıtıdır (APIKey yalnız bir kez döner).
type CreatedPerson struct {
	Person Person `json:"person"`
	APIKey string `json:"api_key"`
}

// Event, SSE akışındaki bir olaydır (hello, request, config, health).
type Event struct {
	Type string
	Data json.RawMessage
}

// Request, "request" olayının gövdesini istek kaydı olarak çözer.
func (e Event) Request() (RequestRecord, error) {
	var r RequestRecord
	err := json.Unmarshal(e.Data, &r)
	return r, err
}

// --- gevşek JSON yardımcıları ---------------------------------------------

// Str, değeri metne çevirir (nil → "").
func Str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case json.Number:
		return x.String()
	case bool:
		return fmt.Sprint(x)
	case float64:
		return fmt.Sprint(x)
	}
	return fmt.Sprint(v)
}

// Bool, değeri mantıksala çevirir (yoksa false).
func Bool(v any) bool {
	b, _ := v.(bool)
	return b
}

// Num, değeri sayıya çevirir (yoksa 0).
func Num(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case json.Number:
		f, _ := x.Float64()
		return f
	}
	return 0
}

// StrList, JSON dizisini metin dilimine çevirir.
func StrList(v any) []string {
	arr, _ := v.([]any)
	out := make([]string, 0, len(arr))
	for _, x := range arr {
		out = append(out, Str(x))
	}
	return out
}

// Map, değeri haritaya çevirir (yoksa nil).
func Map(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

// sameName: kimlik/ad eşlemesi için büyük/küçük harf duyarsız karşılaştırma.
func sameName(a, b string) bool { return strings.EqualFold(a, b) }
