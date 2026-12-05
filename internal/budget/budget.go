package budget

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/tekinaltun/llm-router/internal/store"
)

type Limits struct {
	DailyUSD      float64
	MonthlyUSD    float64
	PerRequestUSD float64
	WarnPercent   int
	Action        string // stop|economy
}

type PersonLimits struct {
	ID         string
	DailyUSD   float64
	MonthlyUSD float64
}

type Manager struct {
	mu    sync.Mutex
	store *store.Store
}

func New(st *store.Store) *Manager { return &Manager{store: st} }

var (
	ErrDailyLimit    = errors.New("daily budget exhausted")
	ErrMonthlyLimit  = errors.New("monthly budget exhausted")
	ErrPersonDaily   = errors.New("person daily budget exhausted")
	ErrPersonMonthly = errors.New("person monthly budget exhausted")
	ErrPerRequest    = errors.New("request estimate exceeds the per-request ceiling")
	ErrOverage       = errors.New("budget overage action is stop")
)

// Begin atomically reserves the maximum estimated amount before the request is
// sent. The mutex serialises concurrent callers so 50 simultaneous requests
// cannot collectively cross a limit.
func (m *Manager) Begin(requestID string, lim Limits, pl *PersonLimits, estimateUSD float64) error {
	if estimateUSD < 0 {
		estimateUSD = 0
	}
	if lim.PerRequestUSD > 0 && estimateUSD > lim.PerRequestUSD {
		return fmt.Errorf("%w: $%.4f > $%.4f", ErrPerRequest, estimateUSD, lim.PerRequestUSD)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	// Clear stale reservations first.
	m.store.PurgeReservations()

	day, month := periods()
	dailySpent, err := m.store.SpendSince(day, "")
	if err != nil {
		return err
	}
	monthlySpent, err := m.store.SpendSince(month, "")
	if err != nil {
		return err
	}
	rDaily, _ := m.store.ReservedForScope("global:daily")
	rMonthly, _ := m.store.ReservedForScope("global:monthly")
	if lim.DailyUSD > 0 && dailySpent+rDaily+estimateUSD > lim.DailyUSD+1e-9 {
		if lim.Action == "economy" && estimateUSD > 0 {
			return ErrOverage
		}
		return ErrDailyLimit
	}
	if lim.MonthlyUSD > 0 && monthlySpent+rMonthly+estimateUSD > lim.MonthlyUSD+1e-9 {
		if lim.Action == "economy" && estimateUSD > 0 {
			return ErrOverage
		}
		return ErrMonthlyLimit
	}
	scopes := []struct {
		scope  string
		amount float64
	}{
		{"global:daily", estimateUSD},
		{"global:monthly", estimateUSD},
	}
	if pl != nil && pl.ID != "" {
		pd, _ := m.store.SpendSince(day, pl.ID)
		pm, _ := m.store.SpendSince(month, pl.ID)
		prd, _ := m.store.ReservedForScope("person:" + pl.ID + ":daily")
		prm, _ := m.store.ReservedForScope("person:" + pl.ID + ":monthly")
		if pl.DailyUSD > 0 && pd+prd+estimateUSD > pl.DailyUSD+1e-9 {
			return ErrPersonDaily
		}
		if pl.MonthlyUSD > 0 && pm+prm+estimateUSD > pl.MonthlyUSD+1e-9 {
			return ErrPersonMonthly
		}
		scopes = append(scopes,
			struct {
				scope  string
				amount float64
			}{"person:" + pl.ID + ":daily", estimateUSD},
			struct {
				scope  string
				amount float64
			}{"person:" + pl.ID + ":monthly", estimateUSD},
		)
	}
	for i, sc := range scopes {
		if err := m.store.InsertReservation(fmt.Sprintf("%s:%d", requestID, i), requestID, sc.scope, sc.amount, 10*time.Minute); err != nil {
			m.store.ReleaseReservation(requestID)
			return err
		}
	}
	return nil
}

// Settle releases the reservation; the request row (with its real cost) must
// already have been inserted so the next check sees the spend.
func (m *Manager) Settle(requestID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.store.ReleaseReservation(requestID)
}

type Snapshot struct {
	DaySpent       float64 `json:"day_spent"`
	MonthSpent     float64 `json:"month_spent"`
	DayReserved    float64 `json:"day_reserved"`
	MonthReserved  float64 `json:"month_reserved"`
	DailyLimit     float64 `json:"daily_limit"`
	MonthlyLimit   float64 `json:"monthly_limit"`
	WarnPercent    int     `json:"warn_percent"`
	RemainingDay   float64 `json:"remaining_day"`
	RemainingMonth float64 `json:"remaining_month"`
	Warn           bool    `json:"warn"`
	Overage        bool    `json:"overage"`
}

func (m *Manager) Snapshot(lim Limits) Snapshot {
	day, month := periods()
	ds, _ := m.store.SpendSince(day, "")
	ms, _ := m.store.SpendSince(month, "")
	dr, _ := m.store.ReservedForScope("global:daily")
	mr, _ := m.store.ReservedForScope("global:monthly")
	s := Snapshot{DaySpent: ds, MonthSpent: ms, DayReserved: dr, MonthReserved: mr,
		DailyLimit: lim.DailyUSD, MonthlyLimit: lim.MonthlyUSD, WarnPercent: lim.WarnPercent}
	if lim.DailyUSD > 0 {
		s.RemainingDay = max(0, lim.DailyUSD-ds-dr)
		s.Warn = s.Warn || (ds+dr) >= lim.DailyUSD*float64(lim.WarnPercent)/100
		s.Overage = s.Overage || (ds+dr) >= lim.DailyUSD
	}
	if lim.MonthlyUSD > 0 {
		s.RemainingMonth = max(0, lim.MonthlyUSD-ms-mr)
		s.Warn = s.Warn || (ms+mr) >= lim.MonthlyUSD*float64(lim.WarnPercent)/100
		s.Overage = s.Overage || (ms+mr) >= lim.MonthlyUSD
	}
	return s
}

func (m *Manager) PersonSpent(id string) (day, month float64) {
	d, mo := periods()
	day, _ = m.store.SpendSince(d, id)
	month, _ = m.store.SpendSince(mo, id)
	return
}

func periods() (time.Time, time.Time) {
	now := time.Now().UTC()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	return day, month
}

// RetryAfter returns seconds until the next daily reset.
func RetryAfter() int {
	now := time.Now().UTC()
	next := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).Add(24 * time.Hour)
	return int(next.Sub(now).Seconds()) + 1
}

func max(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}
