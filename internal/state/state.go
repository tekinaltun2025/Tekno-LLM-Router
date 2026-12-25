package state

import (
	"context"
	"errors"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tekinaltun/llm-router/internal/budget"
	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/limits"
	"github.com/tekinaltun/llm-router/internal/provider"
	"github.com/tekinaltun/llm-router/internal/quota"
	"github.com/tekinaltun/llm-router/internal/ratelimit"
	"github.com/tekinaltun/llm-router/internal/router"
	"github.com/tekinaltun/llm-router/internal/secure"
	"github.com/tekinaltun/llm-router/internal/store"
)

type Event struct {
	Type string      `json:"type"`
	Time time.Time   `json:"time"`
	Data interface{} `json:"data"`
}

type Bus struct {
	mu   sync.Mutex
	subs map[chan Event]struct{}
}

func NewBus() *Bus { return &Bus{subs: map[chan Event]struct{}{}} }

func (b *Bus) Subscribe() chan Event {
	ch := make(chan Event, 32)
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	return ch
}

func (b *Bus) Unsubscribe(ch chan Event) {
	b.mu.Lock()
	if _, ok := b.subs[ch]; ok {
		delete(b.subs, ch)
		close(ch)
	}
	b.mu.Unlock()
}

func (b *Bus) Publish(t string, data interface{}) {
	ev := Event{Type: t, Time: time.Now().UTC(), Data: data}
	b.mu.Lock()
	for ch := range b.subs {
		select {
		case ch <- ev:
		default:
			// Slow UI consumers must never block request handling.
		}
	}
	b.mu.Unlock()
}

// ShareGate tracks shared-listener requests so that switching sharing off can
// cancel every open stream immediately.
type ShareGate struct {
	mu     sync.Mutex
	active map[uint64]context.CancelFunc
	next   uint64
	gen    uint64
	open   bool
}

func NewShareGate() *ShareGate { return &ShareGate{active: map[uint64]context.CancelFunc{}} }

func (g *ShareGate) SetOpen(open bool) {
	g.mu.Lock()
	g.open = open
	g.gen++
	if !open {
		for id, cancel := range g.active {
			cancel()
			delete(g.active, id)
		}
	}
	g.mu.Unlock()
}

func (g *ShareGate) Open() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.open
}

func (g *ShareGate) Wrap(parent context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancel(parent)
	g.mu.Lock()
	if !g.open {
		g.mu.Unlock()
		cancel()
		return ctx, func() {}
	}
	g.next++
	id := g.next
	g.active[id] = cancel
	g.mu.Unlock()
	return ctx, func() {
		cancel()
		g.mu.Lock()
		delete(g.active, id)
		g.mu.Unlock()
	}
}

func (g *ShareGate) KillAll() {
	g.mu.Lock()
	for id, cancel := range g.active {
		cancel()
		delete(g.active, id)
	}
	g.open = false
	g.gen++
	g.mu.Unlock()
}

type App struct {
	mu      sync.RWMutex
	updMu   sync.Mutex // Update'leri baştan sona serileştirir (geri alma başkasını ezmesin)
	cfg     *config.Config
	CfgPath string
	DataDir string

	Store    *store.Store
	Vault    *secure.Vault
	Registry *provider.Registry
	Engine   *router.Engine
	Budget   *budget.Manager
	Limits   *limits.Manager
	Limiter  *ratelimit.Limiter
	Bus      *Bus
	Share    *ShareGate
	Quota    *quota.Manager // sorgu döngüsünü (Run) sunucu başlatır

	Started time.Time
	Version string

	// Yerel CLI için parolasız giriş jetonu (yalnız özeti bellekte).
	localMu sync.Mutex
	local   *localTok

	// shareErr: son paylaşım denemesinin hata metni (arayüzde gösterilir).
	shareErr atomic.Value

	// OnConfigChange is installed by the server to rebuild listeners.
	OnConfigChange atomic.Value // func(*config.Config) error
}

func New(cfg *config.Config, cfgPath, dataDir string, st *store.Store, v *secure.Vault, version string) *App {
	a := &App{CfgPath: cfgPath, DataDir: dataDir, Store: st, Vault: v, Bus: NewBus(),
		Share: NewShareGate(), Started: time.Now().UTC(), Version: version}
	a.cfg = cfg
	a.Registry = provider.New(a.Config, st, v)
	a.Engine = router.New(a.Config, st)
	a.Quota = quota.NewManager(a.Config, st, func(p config.Provider) (string, error) {
		key, _, err := a.Registry.Secret(p)
		return key, err
	})
	a.Engine.Quota = a.Quota
	a.Budget = budget.New(st)
	a.Limits = limits.New(st)
	a.Limiter = ratelimit.New()
	return a
}

func (a *App) Config() *config.Config {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.cfg
}

// Update clones the current config, applies fn, validates and atomically saves
// it, then swaps the in-memory pointer. The UI never edits a live object.
func (a *App) Update(fn func(*config.Config) error) error {
	a.updMu.Lock()
	defer a.updMu.Unlock()
	a.mu.Lock()
	next := a.cfg.Clone()
	if err := fn(next); err != nil {
		a.mu.Unlock()
		return err
	}
	if err := next.Validate(); err != nil {
		a.mu.Unlock()
		return err
	}
	prev := a.cfg
	if err := next.Save(a.CfgPath); err != nil {
		a.mu.Unlock()
		return err
	}
	a.cfg = next
	hook, _ := a.OnConfigChange.Load().(func(*config.Config) error)
	a.mu.Unlock()
	if hook != nil {
		if err := hook(next); err != nil {
			// Dinleyiciler kurulamadı: belleği ve diski eski hâline döndür.
			// Aksi hâlde arayüz "kaydedildi" der ama uygulama eski portlarda
			// çalışmaya devam eder ve erişim kopar.
			log.Printf("config change failed, rolling back: %v", err)
			a.mu.Lock()
			a.cfg = prev
			saveErr := prev.Save(a.CfgPath)
			a.mu.Unlock()
			if saveErr != nil {
				log.Printf("rollback save failed: %v", saveErr)
			}
			if hookErr := hook(prev); hookErr != nil {
				log.Printf("rollback listener apply failed: %v", hookErr)
			}
			return err
		}
	}
	a.Bus.Publish("config", map[string]string{"updated_at": next.UpdatedAt})
	return nil
}

func (a *App) SetConfigHook(fn func(*config.Config) error) { a.OnConfigChange.Store(fn) }

// ShareErr, paylaşım dinleyicisinin neden kurulamadığını döner (yoksa nil).
// Sadece bilgi amaçlıdır: paylaşım hatası yönetim ekranını kapatmaz.
func (a *App) ShareErr() string {
	if v, ok := a.shareErr.Load().(string); ok {
		return v
	}
	return ""
}

// SetShareErr, son paylaşım denemesinin hatasını kaydeder.
func (a *App) SetShareErr(msg string) { a.shareErr.Store(msg) }

func (a *App) SetLanguage(lang string) error {
	return a.Update(func(c *config.Config) error {
		if lang != "tr" && lang != "en" {
			return errors.New("unsupported language")
		}
		c.Language = lang
		return nil
	})
}
