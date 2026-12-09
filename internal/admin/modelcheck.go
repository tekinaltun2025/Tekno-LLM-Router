package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
	"github.com/tekinaltun/llm-router/internal/provider"
)

// Model kontrolü: sağlayıcı listelerini yeniler, modelleri sınar, sonucu ayrıntılı raporlar.

type checkProviderReport struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Listed    int            `json:"listed"`   // sağlayıcının listelediği model sayısı
	Added     int            `json:"added"`    // yeni bulunan
	Delisted  int            `json:"delisted"` // sağlayıcı artık listelemiyor
	Tested    int            `json:"tested"`
	OK        int            `json:"ok"`
	Rejected  int            `json:"rejected"`          // kesin ret (401/403/404) → kapatıldı
	Transient int            `json:"transient"`         // geçici hata → dokunulmadı
	Skipped   int            `json:"skipped"`           // anahtar yok
	Correct   int            `json:"correct"`           // beklenen cevabı (12) veren model
	Thinking  int            `json:"thinking"`          // yanıtı yalnız düşünme içeriğiyle gelen
	AvgMS     int64          `json:"avg_ms"`            // başarılı yanıtların ortalama gecikmesi
	Sample    string         `json:"sample,omitempty"`  // örnek: "model → yanıt"
	Reasons   map[string]int `json:"reasons,omitempty"` // ret/geçici hata dökümü
	Error     string         `json:"error,omitempty"`   // liste alınamadı
	Issue     string         `json:"issue,omitempty"`   // sağlayıcı düzeyinde sorun (anahtar/adres)
}

type checkChange struct {
	Model    string `json:"model"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
	Action   string `json:"action"` // delisted | rejected | reenabled | added | attached
	Reason   string `json:"reason,omitempty"`
	Detail   string `json:"detail,omitempty"` // sağlayıcının hata metni / yanıt örneği
}

type modelCheckStatus struct {
	Running    bool                  `json:"running"`
	Cancelled  bool                  `json:"cancelled,omitempty"`
	Mode       string                `json:"mode"`            // full | list
	Scope      string                `json:"scope,omitempty"` // boş = tüm etkin sağlayıcılar
	Phase      string                `json:"phase,omitempty"`
	StartedAt  string                `json:"started_at,omitempty"`
	FinishedAt string                `json:"finished_at,omitempty"`
	DurationMS int64                 `json:"duration_ms,omitempty"`
	Trigger    string                `json:"trigger,omitempty"` // manual | schedule
	Providers  int                   `json:"providers"`
	Total      int                   `json:"total"`
	Done       int                   `json:"done"`
	Removed    int                   `json:"removed"` // listeden düşen + reddedilen (geriye uyum)
	Failed     int                   `json:"failed"`  // reddedilen
	Delisted   int                   `json:"delisted"`
	Reenabled  int                   `json:"reenabled"`
	Added      int                   `json:"added"`
	Attached   int                   `json:"attached"`
	LastError  string                `json:"last_error,omitempty"`
	Reports    []checkProviderReport `json:"reports,omitempty"`
	Changes    []checkChange         `json:"changes,omitempty"`
}

const maxCheckChanges = 400

func (st *modelCheckStatus) clone() modelCheckStatus {
	c := *st
	c.Reports = make([]checkProviderReport, len(st.Reports))
	for i, r := range st.Reports {
		rr := r
		rr.Reasons = map[string]int{}
		for k, v := range r.Reasons {
			rr.Reasons[k] = v
		}
		c.Reports[i] = rr
	}
	c.Changes = append([]checkChange(nil), st.Changes...)
	return c
}

func (s *Server) bumpCheck(fn func(*modelCheckStatus)) {
	s.checkMu.Lock()
	defer s.checkMu.Unlock()
	if s.check != nil {
		fn(s.check)
	}
}

func (st *modelCheckStatus) report(id string) *checkProviderReport {
	for i := range st.Reports {
		if st.Reports[i].ID == id {
			return &st.Reports[i]
		}
	}
	return nil
}

func (st *modelCheckStatus) change(c checkChange) {
	if len(st.Changes) < maxCheckChanges {
		st.Changes = append(st.Changes, c)
	}
}

// minCheckMinutes: zamanlı kontrolün en kısa aralığı (her kontrol tüm modelleri sınar).
const minCheckMinutes = 15

// metaLastCheck: son kontrolün bitiş zamanı (yeniden başlatmada zamanlayıcı bunu okur).
const metaLastCheck = "model_check_last_at"

// loadLastCheck, son kontrol zamanını kalıcı kayıttan okur.
func (s *Server) loadLastCheck() time.Time {
	if v, ok, _ := s.App.Store.Meta(metaLastCheck); ok {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			return t
		}
	}
	return time.Time{}
}

// effectiveCheckMinutes, yapılandırılan aralığı en az minCheckMinutes'e yükseltir (0 = kapalı).
func effectiveCheckMinutes(m int) int {
	if m <= 0 {
		return 0
	}
	if m < minCheckMinutes {
		return minCheckMinutes
	}
	return m
}

// checkErr, kontrol raporuna bir hata metni ekler.
func (s *Server) checkErr(msg string) {
	s.bumpCheck(func(x *modelCheckStatus) {
		if x.LastError == "" {
			x.LastError = msg
		} else {
			x.LastError += "; " + msg
		}
	})
}

// prunedEntry: bir modelin yönlendirmeden çıkarıldığı özel yönlendirme adları.
// Model sonradan yeniden açılırsa bu yönlendirmelere geri eklenir.
type prunedEntry struct {
	Model  string   `json:"model"`
	Routes []string `json:"routes"`
}

const (
	metaPruned = "model_check_pruned"
	maxPruned  = 300 // kayıt sınırlı kalır; en eskiler düşer
)

func (s *Server) loadPruned() []prunedEntry {
	var list []prunedEntry
	if v, ok, _ := s.App.Store.Meta(metaPruned); ok {
		_ = json.Unmarshal([]byte(v), &list)
	}
	return list
}

func (s *Server) savePruned(list []prunedEntry) {
	if len(list) > maxPruned {
		list = list[len(list)-maxPruned:]
	}
	if b, err := json.Marshal(list); err == nil {
		_ = s.App.Store.SetMeta(metaPruned, string(b))
	}
}

// recordPruned, çıkarılan model → yönlendirme adlarını saklar (aynı modelin eski kaydıyla birleştirir).
func (s *Server) recordPruned(now map[string][]string) {
	if len(now) == 0 {
		return
	}
	list := s.loadPruned()
	for model, routes := range now {
		if len(routes) == 0 {
			continue
		}
		merged := routes
		for i, e := range list {
			if e.Model == model {
				merged = unionStrings(e.Routes, routes)
				list = append(list[:i], list[i+1:]...)
				break
			}
		}
		list = append(list, prunedEntry{Model: model, Routes: merged})
	}
	s.savePruned(list)
}

// dropPruned, geri eklenen modellerin kayıtlarını siler.
func (s *Server) dropPruned(models map[string]bool) {
	if len(models) == 0 {
		return
	}
	list := s.loadPruned()
	kept := list[:0]
	for _, e := range list {
		if !models[e.Model] {
			kept = append(kept, e)
		}
	}
	s.savePruned(kept)
}

// restoreToRoutes, modeli eskiden çıkarıldığı yönlendirmelere geri ekler: yönlendirme
// hâlâ varsa ve model içinde değilse sona eklenir. Eklenen yönlendirme adlarını döner.
func restoreToRoutes(c *config.Config, id string, routes []string) []string {
	var done []string
	for _, name := range routes {
		for i := range c.Routing.Routes {
			r := &c.Routing.Routes[i]
			if r.Name != name || containsStr(r.Models, id) {
				continue
			}
			r.Models = append(r.Models, id)
			done = append(done, name)
		}
	}
	return done
}

// startCheck, arka planda model kontrolünü başlatır. Zaten çalışıyorsa false.
func (s *Server) startCheck(mode, scope, trigger string) bool {
	select {
	case <-s.done:
		return false // sunucu kapanıyor
	default:
	}
	s.checkMu.Lock()
	if s.check != nil && s.check.Running {
		s.checkMu.Unlock()
		return false
	}
	if mode != "list" {
		mode = "full"
	}
	st := &modelCheckStatus{Running: true, Mode: mode, Scope: scope, Trigger: trigger, Phase: "discover",
		StartedAt: time.Now().UTC().Format(time.RFC3339)}
	ctx, cancel := context.WithCancel(context.Background())
	s.check = st
	s.checkCancel = cancel
	s.checkMu.Unlock()
	go s.runModelCheck(ctx, st)
	return true
}

type checkHistoryItem struct {
	StartedAt  string `json:"started_at"`
	DurationMS int64  `json:"duration_ms"`
	Mode       string `json:"mode"`
	Scope      string `json:"scope,omitempty"`
	Trigger    string `json:"trigger"`
	Cancelled  bool   `json:"cancelled,omitempty"`
	Providers  int    `json:"providers"`
	Tested     int    `json:"tested"`
	Failed     int    `json:"failed"`
	Delisted   int    `json:"delisted"`
	Reenabled  int    `json:"reenabled"`
	Added      int    `json:"added"`
	Issues     int    `json:"issues"`
}

func (s *Server) loadCheckState() ([]checkHistoryItem, *modelCheckStatus) {
	var hist []checkHistoryItem
	if v, ok, _ := s.App.Store.Meta("model_check_history"); ok {
		_ = json.Unmarshal([]byte(v), &hist)
	}
	var last *modelCheckStatus
	if v, ok, _ := s.App.Store.Meta("model_check_last"); ok {
		var st modelCheckStatus
		if json.Unmarshal([]byte(v), &st) == nil {
			st.Running = false
			last = &st
		}
	}
	return hist, last
}

func (s *Server) saveCheckState(st *modelCheckStatus) {
	hist, _ := s.loadCheckState()
	issues := 0
	for _, r := range st.Reports {
		if r.Issue != "" || r.Error != "" {
			issues++
		}
	}
	hist = append([]checkHistoryItem{{StartedAt: st.StartedAt, DurationMS: st.DurationMS, Mode: st.Mode, Scope: st.Scope,
		Trigger: st.Trigger, Cancelled: st.Cancelled, Providers: st.Providers, Tested: st.Total, Failed: st.Failed,
		Delisted: st.Delisted, Reenabled: st.Reenabled, Added: st.Added, Issues: issues}}, hist...)
	if len(hist) > 12 {
		hist = hist[:12]
	}
	if b, err := json.Marshal(hist); err == nil {
		_ = s.App.Store.SetMeta("model_check_history", string(b))
	}
	if b, err := json.Marshal(st); err == nil {
		_ = s.App.Store.SetMeta("model_check_last", string(b))
	}
}

func (s *Server) getModelCheck(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	hist, last := s.loadCheckState()
	s.checkMu.Lock()
	var st modelCheckStatus
	switch {
	case s.check != nil:
		st = s.check.clone()
	case last != nil:
		st = *last
	}
	s.checkMu.Unlock()
	cfg := s.App.Config()
	// Güncel sağlayıcı listesi: son kontrolün anlık görüntüsünden bağımsız, şu anki yapılandırmadan.
	type provRow struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		Kind         string `json:"kind"`
		Enabled      bool   `json:"enabled"`
		KeyPresent   bool   `json:"key_present"`
		ModelsTotal  int    `json:"models_total"`
		ModelsOn     int    `json:"models_enabled"`
		ModelsAuto   int    `json:"models_auto_disabled"`
		ModelsManual int    `json:"models_manual_off"`
	}
	var provs []provRow
	idx := map[string]int{}
	for _, p := range cfg.Providers {
		keyOK := p.AuthStyle == "none" || s.App.Registry.HasSecret(p)
		// Sağlayıcılar sayfasındaki "eklenmiş" ölçütüyle aynı: adresi var ve (anahtarsız/anahtarı var/özel).
		if p.BaseURL == "" || !(keyOK || p.Kind == "custom") {
			continue
		}
		idx[p.ID] = len(provs)
		provs = append(provs, provRow{ID: p.ID, Name: p.Name, Kind: p.Kind, Enabled: p.Enabled, KeyPresent: keyOK})
	}
	for _, m := range cfg.Models {
		i, ok := idx[m.ProviderID]
		if !ok {
			continue
		}
		provs[i].ModelsTotal++
		switch {
		case m.Enabled:
			provs[i].ModelsOn++
		case m.AutoDisabled:
			provs[i].ModelsAuto++
		default:
			provs[i].ModelsManual++
		}
	}
	WriteJSON(w, 200, map[string]any{
		"check":     st,
		"minutes":   cfg.Features.ModelCheckMinutes,
		"history":   hist,
		"providers": provs,
		"next_at":   s.nextCheckAt(cfg.Features.ModelCheckMinutes),
	})
}

// nextCheckAt, zamanlı kontrolün tahmini sonraki zamanını verir (kapalıysa boş).
func (s *Server) nextCheckAt(mins int) string {
	mins = effectiveCheckMinutes(mins)
	if mins <= 0 {
		return ""
	}
	s.checkMu.Lock()
	last := s.lastCheck
	s.checkMu.Unlock()
	if last.IsZero() {
		return time.Now().Add(time.Minute).UTC().Format(time.RFC3339)
	}
	return last.Add(time.Duration(mins) * time.Minute).UTC().Format(time.RFC3339)
}

func (s *Server) startModelCheck(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var req struct {
		Mode     string `json:"mode"`
		Provider string `json:"provider"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.Provider != "" {
		if p, ok := s.App.Config().Provider(req.Provider); !ok || !p.Enabled {
			WriteJSON(w, 400, map[string]any{"error": "sağlayıcı bulunamadı ya da kapalı"})
			return
		}
	}
	started := s.startCheck(req.Mode, req.Provider, "manual")
	WriteJSON(w, 202, map[string]any{"ok": true, "started": started})
}

func (s *Server) cancelModelCheck(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	s.checkMu.Lock()
	cancel := s.checkCancel
	running := s.check != nil && s.check.Running
	s.checkMu.Unlock()
	if running && cancel != nil {
		cancel()
	}
	WriteJSON(w, 200, map[string]any{"ok": true, "cancelled": running})
}

func (s *Server) putModelCheckSchedule(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var req struct {
		Minutes int `json:"minutes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		WriteJSON(w, 400, map[string]any{"error": "invalid JSON"})
		return
	}
	if req.Minutes < 0 {
		req.Minutes = 0
	}
	if req.Minutes > 1440 {
		WriteJSON(w, 400, map[string]any{"error": "en fazla 1440 dakika"})
		return
	}
	// 1-14 dakika reddedilmez, en kısa aralığa (15 dk) yükseltilir.
	req.Minutes = effectiveCheckMinutes(req.Minutes)
	err := s.App.Update(func(c *config.Config) error {
		c.Features.ModelCheckMinutes = req.Minutes
		return nil
	})
	if err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	s.App.Store.Audit("admin", "model_check_schedule", "")
	WriteJSON(w, 200, map[string]any{"ok": true, "minutes": req.Minutes})
}

// modelCheckScheduler, yapılandırılmış aralıkta kontrolü tetikler.
func (s *Server) modelCheckScheduler() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-ticker.C:
		}
		mins := effectiveCheckMinutes(s.App.Config().Features.ModelCheckMinutes)
		if mins <= 0 {
			continue
		}
		s.checkMu.Lock()
		running := s.check != nil && s.check.Running
		last := s.lastCheck
		s.checkMu.Unlock()
		if running {
			continue
		}
		if !last.IsZero() && time.Since(last) < time.Duration(mins)*time.Minute {
			continue
		}
		s.startCheck("full", "", "schedule")
	}
}

// reasonLabel, bir test hatasını rapordaki kısa nedene çevirir.
func truncateStr(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func reasonLabel(err error) (label string, definitive bool) {
	var he *provider.HTTPStatusError
	if errors.As(err, &he) {
		switch {
		case he.Status == 401:
			return "401 yetkisiz", true
		case he.Status == 403:
			return "403 erişim yok", true
		case he.Status == 404:
			return "404 model yok", true
		case he.Status == 429:
			return "429 sınır", false
		case he.Status >= 500:
			return "5xx sağlayıcı hatası", false
		}
		return fmt.Sprintf("%d reddetti", he.Status), false
	}
	if errors.Is(err, provider.ErrEmptyReply) {
		return "boş yanıt", true
	}
	if errors.Is(err, provider.ErrBadResponse) {
		return "geçersiz yanıt", true
	}
	if errors.Is(err, context.DeadlineExceeded) || strings.Contains(strings.ToLower(err.Error()), "timeout") {
		return "zaman aşımı", false
	}
	return "ağ hatası", false
}

func (s *Server) runModelCheck(ctx context.Context, st *modelCheckStatus) {
	t0 := time.Now()
	defer func() {
		s.checkMu.Lock()
		st.Running = false
		st.Phase = "done"
		st.Cancelled = ctx.Err() != nil
		st.FinishedAt = time.Now().UTC().Format(time.RFC3339)
		st.DurationMS = time.Since(t0).Milliseconds()
		s.lastCheck = time.Now()
		snap := st.clone()
		s.checkMu.Unlock()
		// Zamanlayıcı yeniden başlatmada tam sınamaya hemen girmesin.
		_ = s.App.Store.SetMeta(metaLastCheck, s.lastCheck.UTC().Format(time.RFC3339))
		s.saveCheckState(&snap)
		s.App.Store.Audit("admin", "model_check", fmt.Sprintf("mode=%s failed=%d delisted=%d", snap.Mode, snap.Failed, snap.Delisted))
	}()
	phase := func(p string) { s.bumpCheck(func(x *modelCheckStatus) { x.Phase = p }) }

	cfg := s.App.Config()
	before := map[string]bool{} // kontrol başlamadan önce var olan modeller
	for _, m := range cfg.Models {
		before[m.ID] = true
	}
	var providers []config.Provider
	for _, p := range cfg.Providers {
		if p.Enabled && (st.Scope == "" || p.ID == st.Scope) {
			providers = append(providers, p)
		}
	}
	s.bumpCheck(func(x *modelCheckStatus) {
		x.Providers = len(providers)
		for _, p := range providers {
			x.Reports = append(x.Reports, checkProviderReport{ID: p.ID, Name: p.Name, Reasons: map[string]int{}})
		}
	})
	rep := func(id string, fn func(*checkProviderReport)) {
		s.bumpCheck(func(x *modelCheckStatus) {
			if r := x.report(id); r != nil {
				fn(r)
			}
		})
	}
	nameOf := func(c *config.Config, id string) string {
		if m, ok := c.Model(id); ok && m.DisplayName != "" {
			return m.DisplayName
		}
		return id
	}

	// 1) Sağlayıcıların kendi /models listesini yenile.
	phase("discover")
	discovered := map[string]map[string]bool{}
	for _, p := range providers {
		if ctx.Err() != nil {
			return
		}
		c1, cancel := context.WithTimeout(ctx, 20*time.Second)
		models, err := s.App.Registry.DiscoverModels(c1, p.ID)
		cancel()
		if err != nil {
			rep(p.ID, func(r *checkProviderReport) { r.Error = discoverHint(err) })
			continue
		}
		rep(p.ID, func(r *checkProviderReport) { r.Listed = len(models) })
		if len(models) == 0 {
			rep(p.ID, func(r *checkProviderReport) { r.Error = "sağlayıcı boş model listesi döndürdü" })
			continue
		}
		switch p.Kind {
		case "custom", "lmstudio", "claudecode":
			set := map[string]bool{}
			for _, m := range models {
				set[m.ID] = true
			}
			discovered[p.ID] = set
		}
		c2, cancel2 := context.WithTimeout(ctx, 20*time.Second)
		dr, derr := s.discoverModels(c2, p)
		cancel2()
		rep(p.ID, func(r *checkProviderReport) {
			r.Added = dr.Added
			if derr != nil {
				r.Error = "yeni modeller kaydedilemedi: " + discoverHint(derr)
			}
		})
	}

	// 2) Listeden düşenleri kapat; kısmi/şüpheli kısa listeye güvenme.
	phase("delist")
	if len(discovered) > 0 {
		var delisted []checkChange
		prunedNow := map[string][]string{}
		err := s.App.Update(func(c *config.Config) error {
			known := map[string]int{}
			missing := map[string]int{}
			for _, m := range c.Models {
				set, ok := discovered[m.ProviderID]
				if !ok || !(m.Enabled || m.AutoDisabled) {
					continue
				}
				known[m.ProviderID]++
				if !set[m.UpstreamID] {
					missing[m.ProviderID]++
				}
			}
			for i := range c.Models {
				m := &c.Models[i]
				set, ok := discovered[m.ProviderID]
				if !ok || set[m.UpstreamID] {
					continue
				}
				// Elle kapatılmış modele dokunulmaz.
				if !m.Enabled && !m.AutoDisabled {
					continue
				}
				// Liste yarıdan fazlasını kaybettiriyorsa (geçici/kısmi yanıt) dokunma.
				if known[m.ProviderID] >= 8 && missing[m.ProviderID]*2 > known[m.ProviderID] {
					continue
				}
				if m.Enabled {
					delisted = append(delisted, checkChange{Model: m.ID, Name: nameOf(c, m.ID), Provider: m.ProviderID, Action: "delisted", Reason: "sağlayıcı artık listelemiyor"})
					m.Enabled = false
					m.AutoDisabled = true
					if routes := pruneModel(c, m.ID); len(routes) > 0 {
						prunedNow[m.ID] = routes
					}
				}
			}
			return nil
		})
		if err != nil {
			s.checkErr("listeden düşenler kaydedilemedi: " + err.Error())
			delisted = nil
		} else {
			s.recordPruned(prunedNow)
		}
		s.bumpCheck(func(x *modelCheckStatus) {
			for _, d := range delisted {
				x.Delisted++
				x.Removed++
				if r := x.report(d.Provider); r != nil {
					r.Delisted++
				}
				x.change(d)
			}
		})
	}

	if st.Mode == "list" {
		return
	}

	// 3) Her modeli küçük bir istekle sına.
	phase("test")
	cfg = s.App.Config()
	type job struct {
		id    string
		prov  config.Provider
		upstr string
	}
	var jobs []job
	enabledProv := map[string]config.Provider{}
	for _, p := range providers {
		enabledProv[p.ID] = p
	}
	for _, m := range cfg.Models {
		p, ok := enabledProv[m.ProviderID]
		if !ok || p.Kind == "claudecode" {
			continue
		}
		if !m.Enabled && !m.AutoDisabled {
			continue // elle kapatılmış
		}
		if p.AuthStyle != "none" && !s.App.Registry.HasSecret(p) {
			rep(p.ID, func(r *checkProviderReport) { r.Skipped++; r.Issue = "API anahtarı yok; test edilmedi" })
			continue
		}
		jobs = append(jobs, job{id: m.ID, prov: p, upstr: m.UpstreamID})
	}
	s.bumpCheck(func(x *modelCheckStatus) { x.Total = len(jobs); x.Done = 0 })

	sem := make(chan struct{}, 6)
	provSem := map[string]chan struct{}{} // sağlayıcı başına en çok 3 eşzamanlı sınama
	for _, p := range providers {
		provSem[p.ID] = make(chan struct{}, 3)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	detail := map[string]string{}             // kesin ret: model → sağlayıcının hata metni
	failed := map[string]string{}             // kesin ret: model → neden
	inconclusive := map[string]bool{}         // geçici hata: durum değişmez
	tested := map[string]bool{}               // sınanıp geçenler
	rejectedBy := map[string]map[string]int{} // sağlayıcı → neden → adet
	for _, j := range jobs {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		provSem[j.prov.ID] <- struct{}{}
		go func(j job) {
			defer wg.Done()
			defer func() { <-sem; <-provSem[j.prov.ID] }()
			c3, cancel := context.WithTimeout(ctx, 40*time.Second)
			pr, err := s.App.Registry.ProbeModel(c3, j.prov.ID, j.upstr)
			cancel()
			// Boş/geçersiz yanıt tek seferlik takılma olabilir: bir kez daha dene.
			if err != nil && ctx.Err() == nil && (errors.Is(err, provider.ErrEmptyReply) || errors.Is(err, provider.ErrBadResponse)) {
				c4, cancel4 := context.WithTimeout(ctx, 40*time.Second)
				pr, err = s.App.Registry.ProbeModel(c4, j.prov.ID, j.upstr)
				cancel4()
			}
			if ctx.Err() != nil {
				return
			}
			label := ""
			mu.Lock()
			if err != nil {
				l, def := reasonLabel(err)
				label = l
				if def {
					failed[j.id] = l
					if len(err.Error()) > 0 {
						detail[j.id] = truncateStr(err.Error(), 160)
					}
					if rejectedBy[j.prov.ID] == nil {
						rejectedBy[j.prov.ID] = map[string]int{}
					}
					rejectedBy[j.prov.ID][l]++
				} else {
					inconclusive[j.id] = true
				}
			} else {
				tested[j.id] = true
			}
			mu.Unlock()
			rep(j.prov.ID, func(r *checkProviderReport) {
				r.Tested++
				switch {
				case err == nil:
					r.OK++
					if pr.Correct {
						r.Correct++
					}
					if pr.Thinking {
						r.Thinking++
					}
					r.AvgMS = (r.AvgMS*int64(r.OK-1) + pr.LatencyMS) / int64(r.OK)
					if r.Sample == "" && pr.Reply != "" {
						r.Sample = j.upstr + " → " + pr.Reply
					}
				default:
					r.Reasons[label]++
					if _, def := reasonLabel(err); def {
						r.Rejected++
					} else {
						r.Transient++
					}
				}
			})
			s.bumpCheck(func(x *modelCheckStatus) { x.Done++ })
		}(j)
	}
	wg.Wait()
	if ctx.Err() != nil {
		return // iptal: hiçbir değişiklik uygulanmaz
	}

	// Sağlayıcı düzeyinde sorun: modellerin çoğu aynı nedenle reddedildiyse kapatma
	// (geçersiz anahtar ya da yanlış adres tüm kataloğu silmesin).
	providerIssue := map[string]string{}
	for pid, reasons := range rejectedBy {
		rejected, topLabel, topN := 0, "", 0
		for l, n := range reasons {
			rejected += n
			if n > topN {
				topLabel, topN = l, n
			}
		}
		var testedN int
		s.bumpCheck(func(x *modelCheckStatus) {
			if r := x.report(pid); r != nil {
				testedN = r.Tested
			}
		})
		switch {
		case strings.HasPrefix(topLabel, "401") && rejected >= 1:
			providerIssue[pid] = "API anahtarı geçersiz ya da yetkisiz (401); modeller kapatılmadı"
		case testedN >= 3 && rejected*10 >= testedN*8 && (strings.HasPrefix(topLabel, "403") || strings.HasPrefix(topLabel, "404") ||
			topLabel == "boş yanıt" || topLabel == "geçersiz yanıt"):
			providerIssue[pid] = "modellerin çoğu " + topLabel + " döndü; adres/yetki sorunu olabilir, modeller kapatılmadı"
		}
	}
	for pid, msg := range providerIssue {
		rep(pid, func(r *checkProviderReport) { r.Issue = msg })
	}

	var changes []checkChange
	failedCount, reenabled := 0, 0
	prunedNow := map[string][]string{}
	restoredModels := map[string]bool{}
	prunedIdx := map[string][]string{}
	for _, e := range s.loadPruned() {
		prunedIdx[e.Model] = e.Routes
	}
	err := s.App.Update(func(c *config.Config) error {
		for i := range c.Models {
			m := &c.Models[i]
			if inconclusive[m.ID] {
				continue
			}
			if reason, bad := failed[m.ID]; bad {
				if providerIssue[m.ProviderID] != "" {
					continue
				}
				m.Enabled = false
				m.AutoDisabled = true
				failedCount++
				changes = append(changes, checkChange{Model: m.ID, Name: nameOf(c, m.ID), Provider: m.ProviderID, Action: "rejected", Reason: reason, Detail: detail[m.ID]})
				if routes := pruneModel(c, m.ID); len(routes) > 0 {
					prunedNow[m.ID] = routes
				}
				continue
			}
			if tested[m.ID] && m.AutoDisabled {
				m.Enabled = true
				m.AutoDisabled = false
				reenabled++
				changes = append(changes, checkChange{Model: m.ID, Name: nameOf(c, m.ID), Provider: m.ProviderID, Action: "reenabled", Reason: "sınama geçti"})
				// Yönlendirmeden çıkarılmışsa eski yönlendirmelerine geri dön.
				if routes, ok := prunedIdx[m.ID]; ok {
					restoredModels[m.ID] = true
					for _, name := range restoreToRoutes(c, m.ID, routes) {
						changes = append(changes, checkChange{Model: m.ID, Name: nameOf(c, m.ID), Provider: m.ProviderID, Action: "attached", Reason: "yönlendirmeye geri eklendi: " + name})
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		// Kaydedilemedi: sayaçlar ve değişiklik listesi gerçeği yansıtmalı.
		s.checkErr("sınama sonuçları kaydedilemedi: " + err.Error())
		changes, failedCount, reenabled = nil, 0, 0
	} else {
		s.recordPruned(prunedNow)
		s.dropPruned(restoredModels)
	}

	// 4) Bu kontrolde YENİ bulunan ve sınamayı geçen modelleri ilgili yönlendirmelere iliştir.
	//    Daha önce var olan modellere dokunulmaz: elle çıkarılan ya da istemle seçilen
	//    listeler her kontrolde yeniden dolmasın.
	phase("apply")
	attached := 0
	var attachChanges []checkChange
	err = s.App.Update(func(c *config.Config) error {
		var fresh []core.Model
		for _, m := range c.Models {
			if !before[m.ID] && m.Enabled && (tested[m.ID] || inconclusive[m.ID]) {
				fresh = append(fresh, m)
			}
		}
		for i := range c.Routing.Routes {
			r := &c.Routing.Routes[i]
			if len(r.Models) == 0 || r.Prompt != "" {
				continue // istemle yönetilen listeye otomatik ekleme yapma
			}
			existing := map[string]bool{}
			for _, id := range r.Models {
				existing[id] = true
			}
			cat := routeCategory(r.Name)
			for _, m := range fresh {
				if existing[m.ID] {
					continue
				}
				if cat != "" && !modelFitsCategory(cat, m) {
					continue
				}
				sameProv := false
				for _, id := range r.Models {
					if mm, ok := c.Model(id); ok && mm.ProviderID == m.ProviderID {
						sameProv = true
						break
					}
				}
				if sameProv || cat != "" {
					r.Models = append(r.Models, m.ID)
					attached++
					attachChanges = append(attachChanges, checkChange{Model: m.ID, Name: m.DisplayName, Provider: m.ProviderID, Action: "attached", Reason: "yönlendirme: " + r.Name})
				}
			}
		}
		return nil
	})
	if err != nil {
		s.checkErr("yeni modeller yönlendirmelere eklenemedi: " + err.Error())
		attached, attachChanges = 0, nil
	}
	changes = append(changes, attachChanges...)
	attached = 0
	for _, c := range changes {
		if c.Action == "attached" {
			attached++ // yeni eklenenler + geri eklenenler
		}
	}

	s.bumpCheck(func(x *modelCheckStatus) {
		x.Failed = failedCount
		x.Removed += failedCount
		x.Reenabled = reenabled
		x.Attached = attached
		for _, r := range x.Reports {
			x.Added += r.Added
		}
		for _, c := range changes {
			x.change(c)
		}
	})
}

// definitiveFailure, hatanın sağlayıcının kesin cevabı (401/403/404) olup
// olmadığını söyler. 400 sabit "ping" sondasını beğenmeyen bir model de
// olabilir; zaman aşımı, ağ hatası, 408/429 ve 5xx de geçicidir.
func definitiveFailure(err error) bool {
	var he *provider.HTTPStatusError
	if !errors.As(err, &he) {
		return false
	}
	switch he.Status {
	case 401, 403, 404:
		return true
	}
	return false
}

// routeCategory, grup adını bilinen kategoriye indirger.
func routeCategory(name string) string {
	n := strings.ToLower(name)
	switch {
	case strings.Contains(n, "code"):
		return "code"
	case strings.Contains(n, "fast"):
		return "fast"
	case strings.Contains(n, "best"):
		return "best"
	case strings.Contains(n, "chat"):
		return "chat"
	case n == "auto" || strings.Contains(n, "auto"):
		return ""
	default:
		return ""
	}
}

// modelFitsCategory, modelin kategori grubuna uygunluğunu isim/kademe ile ölçer.
func modelFitsCategory(cat string, m core.Model) bool {
	hay := strings.ToLower(m.ID + " " + m.DisplayName)
	switch cat {
	case "code":
		return strings.Contains(hay, "code") || strings.Contains(hay, "coder") || m.Quality == config.TierBestName
	case "fast":
		return m.Speed == "fast"
	case "best":
		return m.Quality == config.TierBestName
	case "chat":
		return !strings.Contains(hay, "code") && (m.Quality == config.TierBalancedName || m.Quality == config.TierEconomyName)
	}
	return false
}
