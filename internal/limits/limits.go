// Package limits enforces request/token limits instead of money budgets.
package limits

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/store"
)

type Manager struct {
	mu    sync.Mutex
	store *store.Store
}

func New(st *store.Store) *Manager { return &Manager{store: st} }

type ProviderLimits struct {
	RPM           int
	RPD           int
	TPM           int
	TPD           int
	MonthlyTokens int64
}

type PersonLimits struct {
	ID              string
	DailyRequests   int64
	MonthlyRequests int64
	DailyTokens     int64
	MonthlyTokens   int64
}

var (
	ErrPersonDailyRequests   = errors.New("person daily request limit reached")
	ErrPersonMonthlyRequests = errors.New("person monthly request limit reached")
	ErrPersonDailyTokens     = errors.New("person daily token limit reached")
	ErrPersonMonthlyTokens   = errors.New("person monthly token limit reached")
	ErrProviderLimit         = errors.New("provider limit reached")
)

func dayBucket(t time.Time) string    { return t.UTC().Format("2006-01-02") }
func monthBucket(t time.Time) string  { return t.UTC().Format("2006-01") }
func minuteBucket(t time.Time) string { return t.UTC().Format("200601021504") }

// CheckPerson reserves one request and the estimated tokens atomically. The
// caller must adjust the token estimate after the response with AdjustPerson.
func (m *Manager) CheckPerson(p PersonLimits, estimatedTokens int64) error {
	if p.ID == "" {
		return nil
	}
	if estimatedTokens < 0 {
		estimatedTokens = 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	// Count this logical request up front.
	m.store.IncrQuotaN("person:"+p.ID, "requests_day", dayBucket(now), 1)
	m.store.IncrQuotaN("person:"+p.ID, "requests_month", monthBucket(now), 1)
	m.store.IncrQuotaN("person:"+p.ID, "tokens_day", dayBucket(now), estimatedTokens)
	m.store.IncrQuotaN("person:"+p.ID, "tokens_month", monthBucket(now), estimatedTokens)

	reqDay, _ := m.store.Quota("person:"+p.ID, "requests_day", dayBucket(now))
	reqMonth, _ := m.store.Quota("person:"+p.ID, "requests_month", monthBucket(now))
	tokDay, _ := m.store.Quota("person:"+p.ID, "tokens_day", dayBucket(now))
	tokMonth, _ := m.store.Quota("person:"+p.ID, "tokens_month", monthBucket(now))
	if p.DailyRequests > 0 && reqDay > p.DailyRequests {
		return ErrPersonDailyRequests
	}
	if p.MonthlyRequests > 0 && reqMonth > p.MonthlyRequests {
		return ErrPersonMonthlyRequests
	}
	if p.DailyTokens > 0 && tokDay > p.DailyTokens {
		return ErrPersonDailyTokens
	}
	if p.MonthlyTokens > 0 && tokMonth > p.MonthlyTokens {
		return ErrPersonMonthlyTokens
	}
	return nil
}

// AdjustPerson replaces the estimated token reservation with actual usage.
func (m *Manager) AdjustPerson(personID string, estimated, actual int64) {
	if personID == "" {
		return
	}
	delta := actual - estimated
	if delta == 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	m.store.IncrQuotaN("person:"+personID, "tokens_day", dayBucket(now), delta)
	m.store.IncrQuotaN("person:"+personID, "tokens_month", monthBucket(now), delta)
}

// ReleasePerson, CheckPerson'ın peşin yaptığı rezervasyonu (1 istek + tahmini
// token) tümüyle iade eder. Ret/plan hatası gibi isteğin hiç işlenmediği
// durumlarda kullanılır.
func (m *Manager) ReleasePerson(personID string, estimatedTokens int64) {
	if personID == "" {
		return
	}
	if estimatedTokens < 0 {
		estimatedTokens = 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	m.store.IncrQuotaN("person:"+personID, "requests_day", dayBucket(now), -1)
	m.store.IncrQuotaN("person:"+personID, "requests_month", monthBucket(now), -1)
	m.store.IncrQuotaN("person:"+personID, "tokens_day", dayBucket(now), -estimatedTokens)
	m.store.IncrQuotaN("person:"+personID, "tokens_month", monthBucket(now), -estimatedTokens)
}

// ReleaseProvider, CheckProvider rezervasyonunu (istek sayaçları dâhil) iade
// eder; istek sağlayıcıya hiç gönderilmediğinde kullanılır.
func (m *Manager) ReleaseProvider(p config.Provider, estimatedTokens int64) {
	rpm, rpd, tpm, tpd, monthly := p.RateLimitRPM, p.RateLimitRPD, p.RateLimitTPM, p.RateLimitTPD, p.MonthlyTokenQuota
	if rpm == 0 {
		rpm = p.FreeRPM
	}
	if rpd == 0 {
		rpd = p.FreeRPD
	}
	if rpm == 0 && rpd == 0 && tpm == 0 && tpd == 0 && monthly == 0 {
		return // CheckProvider hiçbir şey saymadı
	}
	if estimatedTokens < 0 {
		estimatedTokens = 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	m.store.IncrQuotaN("provider:"+p.ID, "requests_minute", minuteBucket(now), -1)
	m.store.IncrQuotaN("provider:"+p.ID, "requests_day", dayBucket(now), -1)
	m.store.IncrQuotaN("provider:"+p.ID, "tokens_minute", minuteBucket(now), -estimatedTokens)
	m.store.IncrQuotaN("provider:"+p.ID, "tokens_day", dayBucket(now), -estimatedTokens)
	m.store.IncrQuotaN("provider:"+p.ID, "tokens_month", monthBucket(now), -estimatedTokens)
}

// CheckProvider atomically checks configured limits and reserves one request
// plus estimated tokens. Provider limits are optional; zero means unlimited.
func (m *Manager) CheckProvider(p config.Provider, estimatedTokens int64) error {
	if estimatedTokens < 0 {
		estimatedTokens = 0
	}
	rpm, rpd, tpm, tpd, monthly := p.RateLimitRPM, p.RateLimitRPD, p.RateLimitTPM, p.RateLimitTPD, p.MonthlyTokenQuota
	if rpm == 0 {
		rpm = p.FreeRPM
	}
	if rpd == 0 {
		rpd = p.FreeRPD
	}
	if rpm == 0 && rpd == 0 && tpm == 0 && tpd == 0 && monthly == 0 {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	reqMin, _ := m.store.Quota("provider:"+p.ID, "requests_minute", minuteBucket(now))
	reqDay, _ := m.store.Quota("provider:"+p.ID, "requests_day", dayBucket(now))
	tokMin, _ := m.store.Quota("provider:"+p.ID, "tokens_minute", minuteBucket(now))
	tokDay, _ := m.store.Quota("provider:"+p.ID, "tokens_day", dayBucket(now))
	tokMonth, _ := m.store.Quota("provider:"+p.ID, "tokens_month", monthBucket(now))
	if rpm > 0 && reqMin+1 > int64(rpm) {
		return fmt.Errorf("%w: %s RPM %d", ErrProviderLimit, p.Name, rpm)
	}
	if rpd > 0 && reqDay+1 > int64(rpd) {
		return fmt.Errorf("%w: %s RPD %d", ErrProviderLimit, p.Name, rpd)
	}
	if tpm > 0 && tokMin+estimatedTokens > int64(tpm) {
		return fmt.Errorf("%w: %s TPM %d", ErrProviderLimit, p.Name, tpm)
	}
	if tpd > 0 && tokDay+estimatedTokens > int64(tpd) {
		return fmt.Errorf("%w: %s TPD %d", ErrProviderLimit, p.Name, tpd)
	}
	if monthly > 0 && tokMonth+estimatedTokens > monthly {
		return fmt.Errorf("%w: %s monthly token quota %d", ErrProviderLimit, p.Name, monthly)
	}
	m.store.IncrQuotaN("provider:"+p.ID, "requests_minute", minuteBucket(now), 1)
	m.store.IncrQuotaN("provider:"+p.ID, "requests_day", dayBucket(now), 1)
	m.store.IncrQuotaN("provider:"+p.ID, "tokens_minute", minuteBucket(now), estimatedTokens)
	m.store.IncrQuotaN("provider:"+p.ID, "tokens_day", dayBucket(now), estimatedTokens)
	m.store.IncrQuotaN("provider:"+p.ID, "tokens_month", monthBucket(now), estimatedTokens)
	return nil
}

func (m *Manager) AdjustProvider(providerID string, estimated, actual int64) {
	if providerID == "" || actual == estimated {
		return
	}
	delta := actual - estimated
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	m.store.IncrQuotaN("provider:"+providerID, "tokens_minute", minuteBucket(now), delta)
	m.store.IncrQuotaN("provider:"+providerID, "tokens_day", dayBucket(now), delta)
	m.store.IncrQuotaN("provider:"+providerID, "tokens_month", monthBucket(now), delta)
}

type Usage struct {
	RequestsDay    int64 `json:"requests_day"`
	RequestsMonth  int64 `json:"requests_month"`
	TokensDay      int64 `json:"tokens_day"`
	TokensMonth    int64 `json:"tokens_month"`
	RequestsMinute int64 `json:"requests_minute"`
	TokensMinute   int64 `json:"tokens_minute"`
}

func (m *Manager) PersonUsage(id string) Usage {
	now := time.Now()
	u := Usage{}
	u.RequestsDay, _ = m.store.Quota("person:"+id, "requests_day", dayBucket(now))
	u.RequestsMonth, _ = m.store.Quota("person:"+id, "requests_month", monthBucket(now))
	u.TokensDay, _ = m.store.Quota("person:"+id, "tokens_day", dayBucket(now))
	u.TokensMonth, _ = m.store.Quota("person:"+id, "tokens_month", monthBucket(now))
	return u
}

func (m *Manager) ProviderUsage(id string) Usage {
	now := time.Now()
	u := Usage{}
	u.RequestsDay, _ = m.store.Quota("provider:"+id, "requests_day", dayBucket(now))
	u.RequestsMinute, _ = m.store.Quota("provider:"+id, "requests_minute", minuteBucket(now))
	u.TokensDay, _ = m.store.Quota("provider:"+id, "tokens_day", dayBucket(now))
	u.TokensMinute, _ = m.store.Quota("provider:"+id, "tokens_minute", minuteBucket(now))
	u.TokensMonth, _ = m.store.Quota("provider:"+id, "tokens_month", monthBucket(now))
	return u
}

func (m *Manager) ResetPerson(id string) {
	for _, k := range []string{"requests_day", "requests_month", "tokens_day", "tokens_month"} {
		if k == "requests_day" || k == "tokens_day" {
			_, _ = m.store.ResetQuota("person:"+id, k, dayBucket(time.Now()))
		} else {
			_, _ = m.store.ResetQuota("person:"+id, k, monthBucket(time.Now()))
		}
	}
}
func RetryAfter() int {
	now := time.Now().UTC()
	next := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).Add(24 * time.Hour)
	return int(next.Sub(now).Seconds()) + 1
}
