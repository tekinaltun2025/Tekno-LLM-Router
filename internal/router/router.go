package router

import (
	"errors"
	"fmt"
	"math/rand"
	"net"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
	"github.com/tekinaltun/llm-router/internal/store"
)

var (
	ErrUnknownModel = errors.New("unknown model")
	ErrNoCandidate  = errors.New("no model satisfies the hard filters")
)

type Engine struct {
	Cfg   func() *config.Config
	Store *store.Store
	Now   func() time.Time

	rrMu sync.Mutex
	rr   map[string]int
}

func New(cfg func() *config.Config, st *store.Store) *Engine {
	return &Engine{Cfg: cfg, Store: st, Now: time.Now, rr: map[string]int{}}
}

type Input struct {
	Parsed      *core.ChatRequest
	PersonID    string
	AllowModels []string
	Source      string
	Sensitive   bool
	ForceTier   string
	// NoPin bypasses the session pin (used by dry-run).
	NoPin bool
	// NoPersist avoids writing a session (dry-run).
	NoPersist bool
	// Guest is true for any authenticated person/app, never the owner.
	Guest bool
}

type modelInfo struct {
	model core.Model
	prov  config.Provider
}

func (e *Engine) Decide(in Input) (*core.Decision, error) {
	cfg := e.Cfg()
	now := e.Now()
	p := in.Parsed
	if p == nil {
		return nil, errors.New("no parsed request")
	}
	// Kullanıcı tanımlı yönlendirme adı, model alanında doğrudan seçilir.
	// Örn. model: "code" → code listesindeki modeller sırayla denenir.
	if p.Model != "" {
		if r, ok := cfg.CustomRoute(p.Model); ok {
			return e.decideCustomRoute(cfg, in, p, r, now)
		}
	}
	sessionHint := p.SessionHint
	if sessionHint == "" {
		sessionHint = p.UserID
	}
	task, _ := detectTask(p)
	tier := cfg.Routing.DefaultTier
	if p.TierHint != "" {
		tier = p.TierHint
	}
	if in.ForceTier != "" {
		tier = in.ForceTier
	}
	manualID := ""
	if p.Model != "" && !isAutoModel(p.Model) {
		manualID = p.Model
	}
	if in.ForceTier != "" {
		tier = in.ForceTier
	}
	// Explicit auto/<tier>.
	if t := autoTier(p.Model); t != "" {
		tier = t
	}
	if p.ModelHint != "" && !isAutoModel(p.ModelHint) {
		manualID = p.ModelHint
	}

	var sessions *store.Session
	if sessionHint != "" && !in.NoPin && manualID == "" && in.ForceTier == "" {
		s, ok, err := e.Store.GetSession(in.PersonID, sessionHint)
		if err != nil {
			return nil, err
		}
		if ok && now.Sub(s.LastUsed) <= time.Duration(cfg.Routing.IdleMinutes)*time.Minute {
			sessions = &s
		} else if ok {
			e.Store.DeleteSession(in.PersonID, sessionHint)
		}
	}

	// Manual model always wins and is never overwritten.
	if manualID != "" {
		m, ok := resolveManual(cfg, manualID)
		if !ok {
			return nil, fmt.Errorf("%w: %q", ErrUnknownModel, manualID)
		}
		d, err := e.decideManual(cfg, in, p, m, task, tier, sessionHint, now)
		if err != nil {
			return nil, err
		}
		return d, nil
	}

	if sessions != nil {
		m, ok := cfg.Model(sessions.Model)
		prov, pok := cfg.Provider(sessions.Provider)
		if ok && pok && m.Enabled && prov.Enabled && (len(in.AllowModels) == 0 || contains(in.AllowModels, m.ID)) &&
			e.healthOK(m.ID, now) && e.pinPassesFilters(cfg, in, p, m, sessions.Tier, now) {
			tier = sessions.Tier
			task = sessions.Task
			effort := downshift(sessions.Effort, p.EstTokens, len(p.Tools), p.ImageCount)
			d := buildDecision(cfg, m, prov, p.Format, task, tier, effort, "session_pin",
				fmt.Sprintf("Oturum sabit: %s / %s (%s). Oturum boyunca model değişmez.", prov.Name, m.DisplayName, sessions.Effort),
				sessionHint)
			d.Pinned = true
			c := toCandidate(filtered{model: m, prov: prov}, p.Format)
			c.Effort = effort
			d.Candidates = []core.Candidate{c}
			d.Estimate = e.estimate(m, p, now)
			d.Warnings = append(d.Warnings, p.Warnings...)
			if !in.NoPersist {
				if err := e.saveSession(in.PersonID, sessionHint, task, tier, effort, m, false); err != nil {
					return nil, err
				}
			}
			return &d, nil
		}
		e.Store.DeleteSession(in.PersonID, sessionHint)
	}

	// Budget-driven economy override is a documented exception to pinning.
	rule, ok := cfg.Rule(task, tier)
	if !ok {
		tier = cfg.Routing.DefaultTier
		rule, ok = cfg.Rule(task, tier)
		if !ok {
			rule, ok = cfg.Rule(core.TaskDefault, tier)
		}
	}
	if !ok {
		return nil, fmt.Errorf("no routing rule for %s/%s", task, tier)
	}
	cands, rejected := e.filterCandidates(cfg, in, p, rule, tier, now)
	if len(cands) == 0 {
		return nil, fmt.Errorf("%w: %s", ErrNoCandidate, strings.Join(rejected, "; "))
	}
	outputTokens := expectedOutput(p, cfg.Routing.OutputReserveTokens)
	for i := range cands {
		cands[i].cost = estimateCost(cands[i].model, p.EstTokens, outputTokens, now)
	}
	// B4: after hard filters and the quality threshold, choose the cheapest
	// healthy candidate; the remaining candidates become the fallback chain.
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].cost < cands[j].cost })
	chosen := cands[0]
	effort := downshift(rule.Effort, p.EstTokens, len(p.Tools), p.ImageCount)
	maxFB := cfg.Routing.MaxFallbacks
	if maxFB < 0 {
		maxFB = 0
	}
	chain := make([]core.Candidate, 0, maxFB+1)
	c0 := toCandidate(chosen, p.Format)
	c0.Effort = effort
	chain = append(chain, c0)
	for _, c := range cands[1:] {
		if len(chain) > maxFB {
			break
		}
		cc := toCandidate(c, p.Format)
		cc.Effort = effort
		chain = append(chain, cc)
	}
	reason := fmt.Sprintf("Kural %s/%s: %s kalite eşiğini geçen en ucuz sağlıklı hedef %s (%s).",
		task, tier, tier, chosen.model.DisplayName, chosen.prov.Name)
	if in.ForceTier != "" {
		reason = fmt.Sprintf("Bütçe %%100 aşıldı: %s kademesine inildi; %s (%s) seçildi.",
			in.ForceTier, chosen.model.DisplayName, chosen.prov.Name)
	}
	d := buildDecision(cfg, chosen.model, chosen.prov, p.Format, task, tier, effort, "cell_cheapest", reason, sessionHint)
	d.Candidates = chain
	d.Estimate = e.estimate(chosen.model, p, now)
	d.Estimate.ColdUSD = chosen.cost
	d.Warnings = append(d.Warnings, p.Warnings...)
	if in.ForceTier != "" {
		d.Warnings = append(d.Warnings, "bütçe koruması: oturum sabitlemesi geçersiz kılındı")
	}
	if len(rejected) > 0 {
		d.Warnings = append(d.Warnings, "elenen adaylar: "+strings.Join(rejected, "; "))
	}
	if sessions != nil && sessions.Model != "" && sessions.Model != chosen.model.ID {
		// A manual/budget override mid-session can destroy the provider cache.
		prev, _ := cfg.Model(sessions.Model)
		if prev.Price.CacheReadPerMTok > 0 && chosen.model.Price.CacheWritePerMTok > 0 {
			lost := float64(p.EstTokens) / 1e6 * (chosen.model.Price.CacheWritePerMTok - prev.Price.CacheReadPerMTok)
			if lost > 0 {
				d.CacheBreakRisk = &core.CacheBreak{PreviousModel: prev.DisplayName, LostTokens: p.EstTokens, EstimatedUSD: lost}
				d.Warnings = append(d.Warnings, fmt.Sprintf("model değişimi önbelleği sıfırlar; tahmini kayıp $%.6f", lost))
			}
		}
	}
	if !in.NoPersist {
		if err := e.saveSession(in.PersonID, sessionHint, task, tier, effort, chosen.model, false); err != nil {
			return nil, err
		}
	}
	return &d, nil
}

// pinPassesFilters sabitlenmiş modeli sert filtrelerden (yetenek, bağlam,
// izin/yasak, hassas veri, görsel...) geçirir; geçmezse pin yok sayılır.
func (e *Engine) pinPassesFilters(cfg *config.Config, in Input, p *core.ChatRequest, m core.Model, tier string, now time.Time) bool {
	if tier == "" {
		tier = cfg.Routing.DefaultTier
	}
	c, _ := e.filterCandidates(cfg, in, p, config.RouteRule{Primary: m.ID}, tier, now)
	return len(c) > 0
}

// decideCustomRoute, kullanıcı tanımlı sıralı model listesini uygular.
// Strict: listede olmayan model ASLA denenmez. Sıra kullanıcının sırasıdır.
func (e *Engine) decideCustomRoute(cfg *config.Config, in Input, p *core.ChatRequest, route config.CustomRoute, now time.Time) (*core.Decision, error) {
	if len(route.Models) == 0 {
		return nil, fmt.Errorf("yönlendirme %q boş: model ekleyin", route.Name)
	}
	task, _ := detectTask(p)
	tier := cfg.Routing.DefaultTier
	// Kullanıcı modeli bilinçli seçtiği için kalite eşiği uygulanmaz;
	// yalnız sert filtreler (izin, yetenek, sağlık, bağlam) uygulanır.
	cands, rejected := e.routeCandidates(cfg, in, p, route.Models, now)
	if len(cands) == 0 {
		return nil, fmt.Errorf("%w: %s", ErrNoCandidate, strings.Join(rejected, "; "))
	}
	outputTokens := expectedOutput(p, cfg.Routing.OutputReserveTokens)
	for i := range cands {
		cands[i].cost = estimateCost(cands[i].model, p.EstTokens, outputTokens, now)
	}
	switch route.Mode {
	case "random":
		rand.Shuffle(len(cands), func(i, j int) { cands[i], cands[j] = cands[j], cands[i] })
	case "round_robin":
		e.rrMu.Lock()
		start := e.rr[route.Name]
		e.rr[route.Name] = start + 1
		e.rrMu.Unlock()
		if len(cands) > 0 {
			start %= len(cands)
			rot := make([]filtered, 0, len(cands))
			rot = append(rot, cands[start:]...)
			rot = append(rot, cands[:start]...)
			cands = rot
		}
	}
	chosen := cands[0]
	effort := downshift("medium", p.EstTokens, len(p.Tools), p.ImageCount)
	chain := make([]core.Candidate, 0, len(cands))
	for _, c := range cands {
		cc := toCandidate(c, p.Format)
		cc.Effort = effort
		chain = append(chain, cc)
	}
	reason := fmt.Sprintf("Yönlendirme %q (%s): seçilen model %s (%s).", route.Name, routeModeLabel(route.Mode), chosen.model.DisplayName, chosen.prov.Name)
	d := buildDecision(cfg, chosen.model, chosen.prov, p.Format, task, tier, effort, "custom_route:"+route.Name, reason, "")
	d.Candidates = chain
	d.SilentFailover = route.Mode != "random" && route.Mode != "round_robin"
	d.Estimate = e.estimate(chosen.model, p, now)
	d.Estimate.ColdUSD = chosen.cost
	d.Warnings = append(d.Warnings, p.Warnings...)
	if len(rejected) > 0 {
		d.Warnings = append(d.Warnings, "elenen adaylar: "+strings.Join(rejected, "; "))
	}
	return &d, nil
}

type filtered struct {
	model core.Model
	prov  config.Provider
	cost  float64
}

func (e *Engine) filterCandidates(cfg *config.Config, in Input, p *core.ChatRequest, rule config.RouteRule, tier string, now time.Time) ([]filtered, []string) {
	ids := append([]string{rule.Primary}, rule.Fallbacks...)
	var out []filtered
	var rejected []string
	needQuality := core.TierRank(tier)
	for _, id := range ids {
		m, ok := cfg.Model(id)
		if !ok {
			rejected = append(rejected, id+": not in catalog")
			continue
		}
		prov, ok := cfg.Provider(m.ProviderID)
		if !ok || !prov.Enabled {
			rejected = append(rejected, m.ID+": provider disabled")
			continue
		}
		if !m.Enabled {
			rejected = append(rejected, m.ID+": model disabled")
			continue
		}
		if len(in.AllowModels) > 0 && !contains(in.AllowModels, m.ID) {
			rejected = append(rejected, m.ID+": not allowed for this key")
			continue
		}
		if len(cfg.Routing.AllowModels) > 0 && !contains(cfg.Routing.AllowModels, m.ID) {
			rejected = append(rejected, m.ID+": global allowlist")
			continue
		}
		if contains(cfg.Routing.DenyModels, m.ID) {
			rejected = append(rejected, m.ID+": globally denied")
			continue
		}
		if !capsOK(m, p) {
			rejected = append(rejected, m.ID+": capability mismatch (needs "+missingCap(m, p)+")")
			continue
		}
		if m.ContextWindow > 0 && p.EstTokens+int64(cfg.Routing.OutputReserveTokens) > m.ContextWindow {
			rejected = append(rejected, fmt.Sprintf("%s: input %d exceeds context %d", m.ID, p.EstTokens, m.ContextWindow))
			continue
		}
		if cfg.Routing.PriceCeilingPerMTok > 0 &&
			(m.Price.InputPerMTok > cfg.Routing.PriceCeilingPerMTok || m.Price.OutputPerMTok > cfg.Routing.PriceCeilingPerMTok) {
			rejected = append(rejected, m.ID+": above price ceiling")
			continue
		}
		if e.isSensitive(in) && !isLocal(prov) {
			rejected = append(rejected, m.ID+": sensitive data must stay local")
			continue
		}
		if prov.FreeTier && core.TierRank(tier) > 0 {
			rejected = append(rejected, m.ID+": free resources are restricted to the economy tier")
			continue
		}
		if in.Guest && prov.FreeTier {
			rejected = append(rejected, m.ID+": free-tier accounts are closed to guest traffic")
			continue
		}
		if !e.healthOK(m.ID, now) {
			rejected = append(rejected, m.ID+": unhealthy (cooldown)")
			continue
		}
		if core.QualityRank(m.Quality) < needQuality {
			rejected = append(rejected, m.ID+": quality "+m.Quality+" below "+tier)
			continue
		}
		out = append(out, filtered{model: m, prov: prov})
	}
	// If every candidate was rejected only because of the quality threshold,
	// fall back to the best available rather than failing the request. This is
	// visible in the decision reason.
	if len(out) == 0 {
		for _, id := range ids {
			m, ok := cfg.Model(id)
			if !ok || !m.Enabled {
				continue
			}
			prov, ok := cfg.Provider(m.ProviderID)
			if !ok || !prov.Enabled {
				continue
			}
			if len(in.AllowModels) > 0 && !contains(in.AllowModels, m.ID) {
				continue
			}
			if len(cfg.Routing.AllowModels) > 0 && !contains(cfg.Routing.AllowModels, m.ID) {
				continue
			}
			if contains(cfg.Routing.DenyModels, m.ID) {
				continue
			}
			if cfg.Routing.PriceCeilingPerMTok > 0 &&
				(m.Price.InputPerMTok > cfg.Routing.PriceCeilingPerMTok || m.Price.OutputPerMTok > cfg.Routing.PriceCeilingPerMTok) {
				continue
			}
			if !capsOK(m, p) || !e.healthOK(m.ID, now) {
				continue
			}
			if e.isSensitive(in) && !isLocal(prov) {
				continue
			}
			if in.Guest && prov.FreeTier {
				continue
			}
			if m.ContextWindow > 0 && p.EstTokens+int64(cfg.Routing.OutputReserveTokens) > m.ContextWindow {
				continue
			}
			out = append(out, filtered{model: m, prov: prov})
		}
		if len(out) > 0 {
			rejected = append(rejected, "quality threshold relaxed; cheapest available model chosen")
		}
	}
	return out, rejected
}

// routeCandidates, özel yönlendirme listesine sert filtreleri uygular.
// Kalite eşiği YOK; sıra korunur; listede olmayan model eklenmez.
func (e *Engine) routeCandidates(cfg *config.Config, in Input, p *core.ChatRequest, ids []string, now time.Time) ([]filtered, []string) {
	var out []filtered
	var rejected []string
	for _, id := range ids {
		m, ok := cfg.Model(id)
		if !ok {
			rejected = append(rejected, id+": katalogda yok")
			continue
		}
		prov, ok := cfg.Provider(m.ProviderID)
		if !ok || !prov.Enabled {
			rejected = append(rejected, m.ID+": sağlayıcı kapalı")
			continue
		}
		if !m.Enabled {
			rejected = append(rejected, m.ID+": model kapalı")
			continue
		}
		if len(in.AllowModels) > 0 && !contains(in.AllowModels, m.ID) {
			rejected = append(rejected, m.ID+": bu anahtar için izinli değil")
			continue
		}
		if len(cfg.Routing.AllowModels) > 0 && !contains(cfg.Routing.AllowModels, m.ID) {
			rejected = append(rejected, m.ID+": global izin listesinde değil")
			continue
		}
		if contains(cfg.Routing.DenyModels, m.ID) {
			rejected = append(rejected, m.ID+": global yasak listesinde")
			continue
		}
		if !capsOK(m, p) {
			rejected = append(rejected, m.ID+": yetenek uyumsuz ("+missingCap(m, p)+" gerekli)")
			continue
		}
		if m.ContextWindow > 0 && p.EstTokens+int64(cfg.Routing.OutputReserveTokens) > m.ContextWindow {
			rejected = append(rejected, fmt.Sprintf("%s: bağlam aşıldı", m.ID))
			continue
		}
		if cfg.Routing.PriceCeilingPerMTok > 0 &&
			(m.Price.InputPerMTok > cfg.Routing.PriceCeilingPerMTok || m.Price.OutputPerMTok > cfg.Routing.PriceCeilingPerMTok) {
			rejected = append(rejected, m.ID+": fiyat tavanı üstünde")
			continue
		}
		if e.isSensitive(in) && !isLocal(prov) {
			rejected = append(rejected, m.ID+": hassas veri yerelde kalmalı")
			continue
		}
		if in.Guest && prov.FreeTier {
			rejected = append(rejected, m.ID+": ücretsiz hesaplar misafire kapalı")
			continue
		}
		if !e.healthOK(m.ID, now) {
			rejected = append(rejected, m.ID+": sağlıksız (bekleme)")
			continue
		}
		out = append(out, filtered{model: m, prov: prov})
	}
	return out, rejected
}

func routeModeLabel(mode string) string {
	switch mode {
	case "random":
		return "rastgele"
	case "round_robin":
		return "sırayla"
	default:
		return "hata olursa sonraki"
	}
}

func (e *Engine) decideManual(cfg *config.Config, in Input, p *core.ChatRequest, m core.Model, task, tier, sessionHint string, now time.Time) (*core.Decision, error) {
	prov, ok := cfg.Provider(m.ProviderID)
	if !ok || !prov.Enabled {
		return nil, fmt.Errorf("manual model %s: provider disabled", m.ID)
	}
	if !m.Enabled {
		return nil, fmt.Errorf("manual model %s is disabled", m.ID)
	}
	if len(in.AllowModels) > 0 && !contains(in.AllowModels, m.ID) {
		return nil, fmt.Errorf("manual model %s is not allowed for this key", m.ID)
	}
	if len(cfg.Routing.AllowModels) > 0 && !contains(cfg.Routing.AllowModels, m.ID) {
		return nil, fmt.Errorf("manual model %s is not in the global allowlist", m.ID)
	}
	if contains(cfg.Routing.DenyModels, m.ID) {
		return nil, fmt.Errorf("manual model %s is globally denied", m.ID)
	}
	if !capsOK(m, p) {
		return nil, fmt.Errorf("manual model %s lacks a required capability (%s)", m.ID, missingCap(m, p))
	}
	if e.isSensitive(in) && !isLocal(prov) {
		return nil, fmt.Errorf("sensitive request: %s is not local", m.ID)
	}
	if in.Guest && prov.FreeTier {
		return nil, fmt.Errorf("free-tier providers are closed to guest traffic: %s", m.ID)
	}
	if m.ContextWindow > 0 && p.EstTokens+int64(cfg.Routing.OutputReserveTokens) > m.ContextWindow {
		return nil, fmt.Errorf("manual model %s: input exceeds context window", m.ID)
	}
	effort := "medium"
	if rule, ok := cfg.Rule(task, tier); ok {
		effort = rule.Effort
	}
	d := buildDecision(cfg, m, prov, p.Format, task, tier, effort, "explicit_model",
		fmt.Sprintf("Elle seçim: %s / %s. Yönlendirici bu seçimi ezmez.", prov.Name, m.DisplayName), sessionHint)
	d.Manual = true
	d.Estimate = e.estimate(m, p, now)
	c := toCandidate(filtered{model: m, prov: prov}, p.Format)
	c.Effort = effort
	d.Candidates = []core.Candidate{c}
	d.Warnings = append(d.Warnings, p.Warnings...)
	if !in.NoPersist {
		if err := e.saveSession(in.PersonID, sessionHint, task, tier, effort, m, true); err != nil {
			return nil, err
		}
	}
	return &d, nil
}

func buildDecision(cfg *config.Config, m core.Model, p config.Provider, inbound, task, tier, effort, rule, reason, sessionID string) core.Decision {
	base, format := p.ResolveBase(inbound)
	_ = base
	return core.Decision{
		Task: task, Tier: tier, Effort: effort, Rule: rule, Reason: reason,
		Provider: p.ID, ModelID: m.ID, UpstreamID: m.UpstreamID,
		Format: format, SessionID: sessionID,
	}
}

func toCandidate(f filtered, inbound string) core.Candidate {
	base, format := f.prov.ResolveBase(inbound)
	_ = base
	return core.Candidate{ModelID: f.model.ID, Provider: f.prov.ID, UpstreamID: f.model.UpstreamID, Format: format}
}

func (e *Engine) estimate(m core.Model, p *core.ChatRequest, now time.Time) core.Estimate {
	cfg := e.Cfg()
	out := expectedOutput(p, cfg.Routing.OutputReserveTokens)
	cold := core.ComputeCost(m.Price, core.Usage{InputTokens: p.EstTokens, OutputTokens: out}, now)
	warm := cold
	if m.HasCap(core.CapCaching) && p.EstTokens >= int64(m.Price.MinCacheTokens) {
		w := core.Usage{CacheReadTokens: p.EstTokens, OutputTokens: out}
		warm = core.ComputeCost(m.Price, w, now)
	}
	return core.Estimate{ColdUSD: cold.Total, WarmUSD: warm.Total, InputTokens: p.EstTokens, OutputTokens: out, Basis: "tahmin: girdi/4 + beklenen çıktı; gerçek değer sağlayıcı kullanımından"}
}

func estimateCost(m core.Model, in, out int64, now time.Time) float64 {
	return core.ComputeCost(m.Price, core.Usage{InputTokens: in, OutputTokens: out}, now).Total
}

func expectedOutput(p *core.ChatRequest, reserve int64) int64 {
	if p.MaxTokens > 0 {
		if p.MaxTokens < reserve {
			return p.MaxTokens
		}
		if reserve > 0 {
			return reserve
		}
	}
	if reserve <= 0 {
		return 512
	}
	return reserve
}

func (e *Engine) saveSession(personID, hint, task, tier, effort string, m core.Model, manual bool) error {
	if hint == "" {
		return nil
	}
	return e.Store.PutSession(store.Session{Hint: hint, PersonID: personID, Task: task, Tier: tier,
		Effort: effort, Provider: m.ProviderID, Model: m.ID, Manual: manual})
}

// RebindAfterFailover updates a session after a successful fallback so the
// next turn stays on the model that actually worked.
func (e *Engine) RebindAfterFailover(personID, hint, task, tier, effort, modelID string) error {
	if hint == "" {
		return nil
	}
	m, ok := e.Cfg().Model(modelID)
	if !ok {
		return nil
	}
	return e.saveSession(personID, hint, task, tier, effort, m, false)
}

func (e *Engine) healthOK(modelID string, now time.Time) bool {
	if !e.Cfg().Features.HealthChecks {
		return true
	}
	_, until, _, err := e.Store.Health(modelID)
	if err != nil {
		return true
	}
	return until.IsZero() || now.After(until)
}

func (e *Engine) isSensitive(in Input) bool {
	return in.Sensitive && e.Cfg().Routing.SensitiveOnlyLocal
}

func isLocal(p config.Provider) bool {
	if p.Kind == "claudecode" {
		// Yerel köprü olsa da istek Anthropic'e gider: hassas-veri kuralında yerel sayılmaz.
		return false
	}
	if p.Kind == "lmstudio" {
		return true
	}
	return isLocalURL(p.BaseURL)
}

// isLocalURL, ana makine adını ayrıştırıp yalnız gerçek yerel/özel ağ
// adreslerini yerel sayar ("localhost.evil.com" yerel değildir).
func isLocalURL(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	h := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate()
	}
	return false
}

func capsOK(m core.Model, p *core.ChatRequest) bool {
	return missingCap(m, p) == ""
}

// missingCap, isteğin gerektirdiği ama modelde olmayan ilk yeteneği döndürür;
// hepsi varsa "". Elenme mesajlarında nedeni göstermek için kullanılır.
func missingCap(m core.Model, p *core.ChatRequest) string {
	if p.ImageCount > 0 && !m.HasCap(core.CapVision) {
		return core.CapVision
	}
	if len(p.Tools) > 0 && !m.HasCap(core.CapTools) {
		return core.CapTools
	}
	for _, n := range p.Needs {
		switch n {
		case core.CapThinking, core.CapAudio, core.CapVideo, core.CapPDF:
			if !m.HasCap(n) {
				return n
			}
		}
	}
	return ""
}

func contains(xs []string, v string) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

func isAutoModel(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	return s == "" || s == "auto" || strings.HasPrefix(s, "auto/")
}

func autoTier(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "auto/ekonomik", "auto/economic", "auto/ekonomy":
		return core.TierEconomy
	case "auto/dengeli", "auto/balanced":
		return core.TierBalanced
	case "auto/en-iyi", "auto/best":
		return core.TierBest
	}
	return ""
}

// resolveManual accepts the canonical id, the provider's upstream id, or an
// unambiguous suffix. Ambiguity is an error rather than a silent pick.
func resolveManual(cfg *config.Config, want string) (core.Model, bool) {
	want = strings.TrimSpace(want)
	if m, ok := cfg.Model(want); ok {
		return m, true
	}
	var matches []core.Model
	for _, m := range cfg.Models {
		if m.UpstreamID == want || strings.EqualFold(m.UpstreamID, want) {
			matches = append(matches, m)
		}
	}
	if len(matches) == 0 {
		// case-insensitive canonical
		for _, m := range cfg.Models {
			if strings.EqualFold(m.ID, want) {
				matches = append(matches, m)
			}
		}
	}
	if len(matches) == 0 {
		for _, m := range cfg.Models {
			if strings.HasSuffix(strings.ToLower(m.ID), "/"+strings.ToLower(want)) {
				matches = append(matches, m)
			}
		}
	}
	if len(matches) == 1 {
		return matches[0], true
	}
	return core.Model{}, false
}

func downshift(effort string, tokens int64, tools, images int) string {
	if tools > 0 || images > 0 {
		return effort
	}
	if tokens > 1500 {
		return effort
	}
	switch effort {
	case "high":
		return "medium"
	case "medium":
		return "low"
	}
	return effort
}

type taskScore struct {
	task  string
	rule  string
	score int
}

func detectTask(p *core.ChatRequest) (string, string) {
	if p.TaskHint != "" {
		return p.TaskHint, "caller_tag"
	}
	if p.EstTokens > 100_000 {
		return core.TaskLongContext, "token_count>100k"
	}
	var sb strings.Builder
	sb.WriteString(strings.ToLower(p.System))
	for _, m := range p.Messages {
		for _, c := range m.Content {
			if c.Type == "text" {
				sb.WriteString(" ")
				sb.WriteString(strings.ToLower(c.Text))
			}
		}
	}
	text := sb.String()
	if r := []rune(text); len(r) > 8000 {
		text = string(r[len(r)-8000:])
	}
	scores := map[string]int{}
	add := func(task string, words []string, weight int) {
		for _, w := range words {
			if hasWord(text, w) {
				scores[task] += weight
			}
		}
	}
	add(core.TaskWebSearch, []string{"web search", "search the web", "latest news", "current price", "güncel", "internette ara", "web'de ara", "haberleri", "son fiyat", "bugünkü"}, 3)
	add(core.TaskDeepThinking, []string{"think step by step", "reason carefully", "prove", "analyze deeply", "mimari", "kanıtla", "derinlemesine", "adım adım düşün", "kök neden", "trade-off"}, 2)
	add(core.TaskBackground, []string{"summarize", "classify", "extract", "label", "translate", "özetle", "sınıflandır", "etiketle", "çevir", "arka planda", "toplu iş"}, 2)
	bestTask, best := "", 0
	for t, s := range scores {
		if s > best {
			best, bestTask = s, t
		}
	}
	if best > 0 {
		return bestTask, "keyword:" + bestTask
	}
	if p.ToolCount > 0 {
		return core.TaskDefault, "capability:tools"
	}
	if p.ImageCount > 0 {
		return core.TaskDefault, "capability:vision"
	}
	return core.TaskDefault, "default"
}

// hasWord, w'nin metinde kelime başında geçip geçmediğine bakar ("improve"
// içindeki "prove" sayılmaz). Kısa (<=5 harf) kelimelerde kelime sonu da aranır.
func hasWord(text, w string) bool {
	short := len([]rune(w)) <= 5
	from := 0
	for {
		i := strings.Index(text[from:], w)
		if i < 0 {
			return false
		}
		i += from
		end := i + len(w)
		okStart := true
		if i > 0 {
			r, _ := utf8.DecodeLastRuneInString(text[:i])
			okStart = !unicode.IsLetter(r) && !unicode.IsDigit(r)
		}
		okEnd := true
		if short && end < len(text) {
			r, _ := utf8.DecodeRuneInString(text[end:])
			okEnd = !unicode.IsLetter(r) && !unicode.IsDigit(r)
		}
		if okStart && okEnd {
			return true
		}
		from = i + 1
		if from >= len(text) {
			return false
		}
	}
}
