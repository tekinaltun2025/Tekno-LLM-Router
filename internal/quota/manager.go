package quota

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/guard"
	"github.com/tekinaltun/llm-router/internal/store"
)

const (
	metaSnapshots = "quota:snapshots"
	metaInterval  = "quota:interval"

	defaultInterval = 10 // dakika
	minInterval     = 5
	maxInterval     = 1440

	minStale   = 30 * time.Minute
	freeTTL    = 24 * time.Hour
	parallel   = 4
	maxFails   = 3 // bu kadar art arda hatadan sonra saatte bir sorulur
	retryAfter = time.Hour
	recentPoll = 10 * time.Second // bu kadar yeni biten tur "yenile" ile yinelenmez
)

// Fetcher, tek bir sağlayıcının kotasını sorgular.
type Fetcher func(ctx context.Context, p config.Provider) Snapshot

type source struct {
	match func(config.Provider) bool
	fetch Fetcher
}

type record struct {
	// BaseURL: sağlayıcının adresi değişirse eski sonuç geçersiz sayılır.
	BaseURL string   `json:"base_url"`
	Snap    Snapshot `json:"snapshot"` // saklandıktan sonra değiştirilmez
	fails   int
	tried   time.Time
}

// flight, süren bir sorgu turudur; alanları done kapandıktan sonra okunur.
type flight struct {
	seq      uint64
	done     chan struct{}
	complete bool // iptal edilmedi ve hiçbir sağlayıcı atlanmadı
	aborted  bool
}

// Manager, sağlayıcıları düzenli sorgular ve sonuçları View olarak sunar.
type Manager struct {
	Client *http.Client

	cfg        func() *config.Config
	st         *store.Store
	secret     func(config.Provider) (string, error)
	now        func() time.Time
	startDelay time.Duration
	changed    chan struct{}

	mu       sync.RWMutex // aşağıdakileri korur
	records  map[string]record
	sources  []source
	interval int
	lastRun  time.Time

	running *flight // sorgu turları üst üste binmez
	seq     uint64  // başlatılan son turun numarası
	staleAt uint64  // bu numaraya kadarki turlar Invalidate'ten önce başladı
	fullSeq uint64  // son tam turun numarası ve bitişi
	fullAt  time.Time
}

var _ View = (*Manager)(nil)

// NewManager, saklanmış sonuçları ve aralığı yükler; sorguyu Run başlatır.
func NewManager(cfg func() *config.Config, st *store.Store, secret func(config.Provider) (string, error)) *Manager {
	m := &Manager{Client: guard.SafeClient(false, 10*time.Second), cfg: cfg, st: st, secret: secret,
		now: time.Now, startDelay: 5 * time.Second, changed: make(chan struct{}, 1),
		records: map[string]record{}, interval: defaultInterval}
	if v, ok, _ := st.Meta(metaInterval); ok {
		if n, err := strconv.Atoi(v); err == nil && validInterval(n) {
			m.interval = n
		}
	}
	if v, ok, _ := st.Meta(metaSnapshots); ok {
		var saved map[string]record
		if json.Unmarshal([]byte(v), &saved) == nil && saved != nil {
			m.records = saved
		}
	}
	return m
}

// Register, yerleşik bağdaştırıcılardan önce denenen bir kaynak ekler.
func (m *Manager) Register(match func(config.Provider) bool, fetch Fetcher) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sources = append(m.sources, source{match, fetch})
}

func (m *Manager) fetcher(p config.Provider) Fetcher {
	m.mu.RLock()
	sources := m.sources
	m.mu.RUnlock()
	for _, s := range sources {
		if s.match(p) {
			return s.fetch
		}
	}
	return m.builtin(p)
}

// Supports, sağlayıcının kotasını sorgulayacak bir kaynak olup olmadığını bildirir.
func (m *Manager) Supports(p config.Provider) bool { return m.fetcher(p) != nil }

// Run, ctx bitene kadar düzenli sorgu yapar. Aralık 0 ise yalnız değişiklik bekler.
func (m *Manager) Run(ctx context.Context) {
	first := time.Now().Add(m.startDelay)
	for {
		var due <-chan time.Time
		if iv := m.Interval(); iv > 0 {
			at := first
			if last := m.LastRun(); !last.IsZero() {
				at = last.Add(time.Duration(iv) * time.Minute)
			}
			due = time.After(time.Until(at))
		}
		select {
		case <-ctx.Done():
			return
		case <-m.changed:
		case <-due:
			m.poll(ctx, false)
		}
	}
}

// Refresh, desteklenen her etkin sağlayıcıyı sorgular. Süren tur varsa ona
// katılır; son tam tur 10 saniyeden yeniyse bir şey yapmaz. Beklerken ctx'e uyar.
func (m *Manager) Refresh(ctx context.Context) { m.poll(ctx, true) }

// Invalidate, anahtar ya da sağlayıcı değiştiğinde çağrılır: sonraki Refresh
// atlanmaz ve daha önce başlamış bir turla yetinmez. Kendisi sorgu yapmaz.
func (m *Manager) Invalidate() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.staleAt = m.seq
}

// poll, aynı anda tek tur çalıştırır. user=false zamanlayıcıdır: hata veren
// sağlayıcılar seyrek sorulur.
func (m *Manager) poll(ctx context.Context, user bool) {
	for ctx.Err() == nil {
		m.mu.Lock()
		if f := m.running; f != nil {
			m.mu.Unlock()
			select {
			case <-ctx.Done():
				return
			case <-f.done:
			}
			m.mu.RLock()
			current := f.seq > m.staleAt
			m.mu.RUnlock()
			// Tur iptal edildiyse ya da yetmiyorsa yeniden denenir.
			if user && f.complete && current || !user && !f.aborted {
				return
			}
			continue
		}
		age := m.now().Round(0).Sub(m.fullAt)
		if user && m.fullSeq > m.staleAt && age >= 0 && age < recentPoll {
			m.mu.Unlock()
			return
		}
		m.seq++
		f := &flight{seq: m.seq, done: make(chan struct{})}
		m.running = f
		m.mu.Unlock()
		m.round(ctx, f, user)
		return
	}
}

// round, tek bir sorgu turudur.
func (m *Manager) round(ctx context.Context, f *flight, force bool) {
	defer func() {
		m.mu.Lock()
		m.running = nil
		m.mu.Unlock()
		close(f.done)
	}()
	type job struct {
		p     config.Provider
		fetch Fetcher
		old   record
		snap  Snapshot
	}
	var jobs []*job
	skipped := false
	next := map[string]record{} // silinen ve kapatılan sağlayıcılar düşer
	for _, p := range m.cfg().Providers {
		if !p.Enabled {
			continue
		}
		fetch := m.fetcher(p)
		if fetch == nil {
			continue
		}
		m.mu.RLock()
		old := m.records[p.ID]
		m.mu.RUnlock()
		if old.BaseURL != p.BaseURL {
			old = record{}
		}
		if !force && old.fails >= maxFails && m.now().Sub(old.tried) < retryAfter {
			next[p.ID] = old
			skipped = true
			continue
		}
		jobs = append(jobs, &job{p: p, fetch: fetch, old: old})
	}

	var wg sync.WaitGroup
	slots := make(chan struct{}, parallel)
	for _, j := range jobs {
		slots <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-slots; wg.Done() }()
			j.snap = j.fetch(ctx, j.p)
		}()
	}
	wg.Wait()
	// İptal edilen turun hataları eldeki iyi sonuçları silmesin.
	if ctx.Err() != nil {
		f.aborted = true
		return
	}

	// Round(0): uykudan dönünce bayatlık duvar saatine göre hesaplansın.
	now := m.now().Round(0)
	for _, j := range jobs {
		s := j.snap
		s.ProviderID = j.p.ID
		if s.FetchedAt.IsZero() {
			s.FetchedAt = now
		}
		if s.Status != StatusOK {
			s.Windows = nil
		}
		if s.FreeModels == nil {
			s.FreeModels, s.FreeAt = j.old.Snap.FreeModels, j.old.Snap.FreeAt
		} else {
			lower := make([]string, len(s.FreeModels))
			for i, id := range s.FreeModels {
				lower[i] = strings.ToLower(id)
			}
			s.FreeModels = lower
			if s.FreeAt.IsZero() {
				s.FreeAt = now
			}
		}
		fails := 0
		// Anahtar yoksa ağa çıkılmaz; anahtar eklenince beklemeden sorulsun.
		if s.Status == StatusError || s.Status == StatusLogin && s.Note != noteNoKey {
			fails = j.old.fails + 1
		}
		next[j.p.ID] = record{BaseURL: j.p.BaseURL, Snap: s, fails: fails, tried: now}
	}

	f.complete = !skipped
	m.mu.Lock()
	m.records, m.lastRun = next, now
	if f.complete {
		m.fullSeq, m.fullAt = f.seq, now
	}
	m.mu.Unlock()
	b, err := json.Marshal(next)
	if err == nil {
		err = m.st.SetMeta(metaSnapshots, string(b))
	}
	if err != nil {
		log.Printf("quota: sonuçlar saklanamadı: %v", err)
	}
}

// lookup, yalnız hâlâ var olan, etkin ve adresi değişmemiş sağlayıcının sonucunu verir.
func (m *Manager) lookup(id string) (Snapshot, bool) {
	p, ok := m.cfg().Provider(id)
	if !ok || !p.Enabled {
		return Snapshot{}, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	r, ok := m.records[id]
	if !ok || r.BaseURL != p.BaseURL {
		return Snapshot{}, false
	}
	return r.Snap, true
}

// Snapshot, sağlayıcının son sonucunun kopyasını döndürür.
func (m *Manager) Snapshot(providerID string) (Snapshot, bool) {
	s, ok := m.lookup(providerID)
	// slices.Clone boş ama nil olmayan listeyi nil yapmaz.
	s.Windows, s.FreeModels = slices.Clone(s.Windows), slices.Clone(s.FreeModels)
	return s, ok
}

// Snapshots, tüm güncel sağlayıcıların sonuç kopyalarını döndürür.
func (m *Manager) Snapshots() map[string]Snapshot {
	out := map[string]Snapshot{}
	for _, p := range m.cfg().Providers {
		if s, ok := m.Snapshot(p.ID); ok {
			out[p.ID] = s
		}
	}
	return out
}

// Interval, sorgu aralığını dakika olarak döndürür (0 = kapalı).
func (m *Manager) Interval() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.interval
}

func validInterval(n int) bool { return n == 0 || n >= minInterval && n <= maxInterval }

// SetInterval, aralığı saklar ve çalışan döngüye bildirir.
func (m *Manager) SetInterval(minutes int) error {
	if !validInterval(minutes) {
		return errors.New("aralık 0 (kapalı) ya da 5-1440 dakika olmalı")
	}
	if err := m.st.SetMeta(metaInterval, strconv.Itoa(minutes)); err != nil {
		return err
	}
	m.mu.Lock()
	m.interval = minutes
	m.mu.Unlock()
	select {
	case m.changed <- struct{}{}:
	default:
	}
	return nil
}

// LastRun, son tamamlanan sorgu turunun zamanıdır.
func (m *Manager) LastRun() time.Time {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.lastRun
}

// State, View arayüzünü uygular.
func (m *Manager) State(providerID, class string) (State, string) {
	if class == "local" {
		return Unknown, ""
	}
	s, ok := m.lookup(providerID)
	now := m.now()
	stale := max(minStale, 3*time.Duration(m.Interval())*time.Minute)
	if !ok || s.Status != StatusOK || !fresh(now, s.FetchedAt, stale) {
		return Unknown, ""
	}
	state, why := Unknown, ""
	for _, w := range s.Windows {
		if w.Info || w.ResetsAt != nil && !w.ResetsAt.After(now) ||
			w.Scope != class && (w.Scope != ScopeAll || class == ScopeFree) {
			continue
		}
		switch windowState(w) {
		case Empty:
			return Empty, "kota tükendi: " + w.Key
		case Low:
			state, why = Low, "kota azaldı: "+w.Key
		case OK:
			if state == Unknown {
				state = OK
			}
		}
	}
	return state, why
}

// fresh: at geçmişte ve ttl içinde. Gelecekteki bir zaman bayat sayılır.
func fresh(now, at time.Time, ttl time.Duration) bool {
	age := now.Sub(at)
	return age >= 0 && age <= ttl
}

func windowState(w Window) State {
	rem, pct := w.Remaining, w.UsedPercent
	switch {
	case rem == nil && pct == nil:
		return Unknown
	case rem != nil && *rem <= 0 || pct != nil && *pct >= 100:
		return Empty
	case pct != nil && *pct >= 90,
		rem != nil && w.Limit != nil && *w.Limit > 0 && *rem / *w.Limit <= 0.1,
		rem != nil && w.Limit == nil && w.Unit == "usd" && *rem < 1:
		return Low
	}
	return OK
}

// Free, View arayüzünü uygular. Liste, kota sorgusu başarısız olsa da 24 saat geçerlidir.
func (m *Manager) Free(providerID, upstreamModel string) (free, known bool) {
	s, ok := m.lookup(providerID)
	if !ok || s.FreeModels == nil || !fresh(m.now(), s.FreeAt, freeTTL) {
		return false, false
	}
	return slices.Contains(s.FreeModels, strings.ToLower(upstreamModel)), true
}
