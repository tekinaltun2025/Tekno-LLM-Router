package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
	"github.com/tekinaltun/llm-router/internal/provider"
)

type modelCheckStatus struct {
	Running    bool   `json:"running"`
	StartedAt  string `json:"started_at,omitempty"`
	FinishedAt string `json:"finished_at,omitempty"`
	Providers  int    `json:"providers"`
	Total      int    `json:"total"`
	Done       int    `json:"done"`
	Removed    int    `json:"removed"`
	Failed     int    `json:"failed"`
	LastError  string `json:"last_error,omitempty"`
}

func (s *Server) bumpCheck(fn func(*modelCheckStatus)) {
	s.checkMu.Lock()
	defer s.checkMu.Unlock()
	if s.check != nil {
		fn(s.check)
	}
}

// startCheck, arka planda model kontrolünü başlatır. Zaten çalışıyorsa false.
func (s *Server) startCheck() bool {
	s.checkMu.Lock()
	if s.check != nil && s.check.Running {
		s.checkMu.Unlock()
		return false
	}
	st := &modelCheckStatus{Running: true, StartedAt: time.Now().UTC().Format(time.RFC3339)}
	s.check = st
	s.checkMu.Unlock()
	go s.runModelCheck(st)
	return true
}

func (s *Server) getModelCheck(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	s.checkMu.Lock()
	var st modelCheckStatus
	if s.check != nil {
		st = *s.check
	}
	s.checkMu.Unlock()
	WriteJSON(w, 200, map[string]any{
		"check":   st,
		"minutes": s.App.Config().Features.ModelCheckMinutes,
	})
}

func (s *Server) startModelCheck(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	started := s.startCheck()
	WriteJSON(w, 202, map[string]any{"ok": true, "started": started})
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
		mins := s.App.Config().Features.ModelCheckMinutes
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
		s.startCheck()
	}
}

func (s *Server) runModelCheck(st *modelCheckStatus) {
	defer func() {
		s.checkMu.Lock()
		st.Running = false
		st.FinishedAt = time.Now().UTC().Format(time.RFC3339)
		s.lastCheck = time.Now()
		s.checkMu.Unlock()
	}()

	cfg := s.App.Config()
	var providers []config.Provider
	for _, p := range cfg.Providers {
		if p.Enabled {
			providers = append(providers, p)
		}
	}
	s.bumpCheck(func(x *modelCheckStatus) { x.Providers = len(providers) })

	// 1) Sağlayıcıların kendi /models listesini yenile.
	discovered := map[string]map[string]bool{}
	for _, p := range providers {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		models, err := s.App.Registry.DiscoverModels(ctx, p.ID)
		cancel()
		if err != nil || len(models) == 0 {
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
		ctx2, cancel2 := context.WithTimeout(context.Background(), 20*time.Second)
		_, _ = s.discoverModels(ctx2, p)
		cancel2()
	}

	// 2) Keşifle bulunmayan modelleri kapat (yalnız kataloğu keşiften gelen türler).
	if len(discovered) > 0 {
		removed := 0
		_ = s.App.Update(func(c *config.Config) error {
			for i := range c.Models {
				m := &c.Models[i]
				set, ok := discovered[m.ProviderID]
				if !ok || set[m.UpstreamID] {
					continue
				}
				if m.Enabled || m.AutoDisabled {
					removed++
				}
				m.Enabled = false
				m.AutoDisabled = true
				// Sağlayıcı artık listelemiyor: yönlendirme tablosundan da kaldır.
				pruneModel(c, m.ID)
			}
			return nil
		})
		s.bumpCheck(func(x *modelCheckStatus) { x.Removed += removed })
	}

	// 3) Her modeli küçük bir istekle test et.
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
			continue // anahtar yok; yanlış negatif üretme
		}
		jobs = append(jobs, job{id: m.ID, prov: p, upstr: m.UpstreamID})
	}
	s.bumpCheck(func(x *modelCheckStatus) { x.Total = len(jobs); x.Done = 0 })

	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	var mu sync.Mutex
	failed := map[string]bool{}       // sağlayıcı kesin ret verdi
	inconclusive := map[string]bool{} // geçici hata: durum değişmez
	for _, j := range jobs {
		wg.Add(1)
		sem <- struct{}{}
		go func(j job) {
			defer wg.Done()
			defer func() { <-sem }()
			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			_, err := s.App.Registry.TestModel(ctx, j.prov.ID, j.upstr)
			cancel()
			mu.Lock()
			if err != nil {
				if definitiveFailure(err) {
					failed[j.id] = true
				} else {
					inconclusive[j.id] = true
				}
			}
			mu.Unlock()
			s.bumpCheck(func(x *modelCheckStatus) { x.Done++ })
		}(j)
	}
	wg.Wait()

	failedCount := 0
	_ = s.App.Update(func(c *config.Config) error {
		for i := range c.Models {
			m := &c.Models[i]
			if inconclusive[m.ID] {
				continue
			}
			if failed[m.ID] {
				// Sağlayıcı kesin ret verdi: kapat ve yönlendirme tablosundan kaldır.
				m.Enabled = false
				m.AutoDisabled = true
				failedCount++
				pruneModel(c, m.ID)
				continue
			}
			// test edilen ve başarılı olan modeller yeniden açılır
			if m.AutoDisabled {
				m.Enabled = true
				m.AutoDisabled = false
			}
		}
		return nil
	})
	// 4) Test edilip hayatta kalan yeni modelleri mevcut yönlendirmelere iliştir
	//    (kapalı veya reddedilen model yönlendirmeye hiç girmez):
	//     - aynı sağlayıcıdan zaten bir model varsa onun hemen ardına,
	//     - ilgili kategori grubu (code/chat/fast/best) varsa sonuna.
	_ = s.App.Update(func(c *config.Config) error {
		for i := range c.Routing.Routes {
			r := &c.Routing.Routes[i]
			if len(r.Models) == 0 {
				continue
			}
			existing := map[string]bool{}
			for _, id := range r.Models {
				existing[id] = true
			}
			var additions []string
			for _, m := range c.Models {
				if !m.Enabled || existing[m.ID] {
					continue
				}
				// modelin bu gruba ait olup olmadığını kategori adından çıkar
				cat := routeCategory(r.Name)
				if cat != "" && !modelFitsCategory(cat, m) {
					continue
				}
				// aynı sağlayıcıdan en az bir model bu grupta mı?
				sameProv := false
				for _, id := range r.Models {
					if mm, ok := c.Model(id); ok && mm.ProviderID == m.ProviderID {
						sameProv = true
						break
					}
				}
				if sameProv || cat != "" {
					additions = append(additions, m.ID)
				}
			}
			r.Models = append(r.Models, additions...)
		}
		return nil
	})

	s.bumpCheck(func(x *modelCheckStatus) { x.Failed = failedCount })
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

// pruneModel, kaldırılan modeli tüm özel yönlendirmelerden ve eski kural
// zincirlerinden temizler.
func pruneModel(c *config.Config, id string) {
	for i := range c.Routing.Routes {
		r := &c.Routing.Routes[i]
		kept := r.Models[:0]
		for _, m := range r.Models {
			if m != id {
				kept = append(kept, m)
			}
		}
		r.Models = kept
	}
	for i := range c.Routing.Rules {
		rule := &c.Routing.Rules[i]
		if rule.Primary == id {
			if len(rule.Fallbacks) > 0 {
				rule.Primary = rule.Fallbacks[0]
				rule.Fallbacks = rule.Fallbacks[1:]
			}
		}
		kept := rule.Fallbacks[:0]
		for _, f := range rule.Fallbacks {
			if f != id && f != rule.Primary {
				kept = append(kept, f)
			}
		}
		rule.Fallbacks = kept
	}
}
