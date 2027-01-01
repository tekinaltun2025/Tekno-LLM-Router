package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
	"github.com/tekinaltun/llm-router/internal/guard"
)

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	// Alt nesneler ham alınır ve MEVCUT değerin üzerine bindirilir: gövdede
	// gelmeyen alanlar (örn. features.model_check_minutes, connect.require_signed)
	// sıfırlanmaz.
	var body struct {
		Language string          `json:"language"`
		Theme    string          `json:"theme"`
		UIMode   string          `json:"ui_mode"`
		Logging  json.RawMessage `json:"logging"`
		Features json.RawMessage `json:"features"`
		Connect  json.RawMessage `json:"connect"`
		Consent  *bool           `json:"consent"`
		Freebies json.RawMessage `json:"freebies"`
	}
	if err := decode(r, &body); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	overlay := func(raw json.RawMessage, dst any, name string) error {
		if len(raw) == 0 {
			return nil
		}
		if err := json.Unmarshal(raw, dst); err != nil {
			return fmt.Errorf("%s: %v", name, err)
		}
		return nil
	}
	err := s.App.Update(func(c *config.Config) error {
		if body.Language != "" {
			if body.Language != "tr" && body.Language != "en" {
				return fmt.Errorf("language must be tr or en")
			}
			c.Language = body.Language
		}
		if body.Theme != "" {
			if !config.ValidTheme(body.Theme) {
				return fmt.Errorf("theme must be sinyal, sinyal-gece, prizma or klasik")
			}
			c.Theme = body.Theme
		}
		if body.UIMode != "" {
			if !config.ValidUIMode(body.UIMode) {
				return fmt.Errorf("ui_mode must be basic or advanced")
			}
			c.UIMode = body.UIMode
		}
		if len(body.Logging) > 0 {
			if err := overlay(body.Logging, &c.Logging, "logging"); err != nil {
				return err
			}
			if c.Logging.RetentionDays <= 0 || c.Logging.RetentionDays > 3650 {
				return fmt.Errorf("retention must be 1..3650 days")
			}
			if c.Logging.ContentOptIn && c.Logging.ContentMinutes <= 0 {
				return fmt.Errorf("content log duration must be positive")
			}
			c.Logging.MetadataOnly = !c.Logging.ContentOptIn
		}
		if len(body.Features) > 0 {
			if err := overlay(body.Features, &c.Features, "features"); err != nil {
				return err
			}
			if c.Features.ModelCheckMinutes < 0 || c.Features.ModelCheckMinutes > 1440 {
				return fmt.Errorf("model_check_minutes must be 0..1440")
			}
		}
		if len(body.Freebies) > 0 {
			if err := overlay(body.Freebies, &c.Freebies, "freebies"); err != nil {
				return err
			}
			if c.Freebies.MaxScanUSD < 0 {
				return fmt.Errorf("max_scan_usd must not be negative")
			}
		}
		if body.Consent != nil {
			c.Consent.Accepted = *body.Consent
			if *body.Consent {
				c.Consent.AcceptedAt = time.Now().UTC().Format(time.RFC3339)
			} else {
				c.Consent.AcceptedAt = ""
			}
		}
		if len(body.Connect) > 0 {
			if err := overlay(body.Connect, &c.Connect, "connect"); err != nil {
				return err
			}
			if err := checkConnect(c.Connect); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	s.App.Store.Audit("admin", "settings_update", "")
	WriteJSON(w, 200, map[string]any{"ok": true})
}

type providerView struct {
	Provider   config.Provider `json:"provider"`
	KeyPresent bool            `json:"key_present"`
	KeySource  string          `json:"key_source"`
	KeyHint    string          `json:"key_hint"`
	EnvSet     bool            `json:"env_set"`
	Approved   bool            `json:"approved"`
}

func (s *Server) getProviders(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	cfg := s.App.Config()
	var out []providerView
	for _, p := range cfg.Providers {
		_, hint, ok, _ := s.App.Store.ProviderSecret(p.ID)
		envSet := p.EnvVar != "" && strings.TrimSpace(os.Getenv(p.EnvVar)) != ""
		src := "missing"
		if envSet {
			src = "env:" + p.EnvVar
		} else if ok {
			src = "stored"
		}
		out = append(out, providerView{Provider: p, KeyPresent: envSet || ok, KeySource: src,
			KeyHint: hint, EnvSet: envSet, Approved: s.isApproved(p.ID, p.BaseURL)})
	}
	WriteJSON(w, 200, map[string]any{"providers": out})
}

func approvalKey(id, base string) string { return id + "|" + strings.TrimRight(base, "/") }

func (s *Server) isApproved(id, base string) bool {
	if base == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	exp, ok := s.approvals[approvalKey(id, base)]
	return ok && time.Now().Before(exp)
}

func (s *Server) markApproved(id, base string) {
	s.mu.Lock()
	s.approvals[approvalKey(id, base)] = time.Now().Add(30 * time.Minute)
	s.mu.Unlock()
}

// withNewBase, sağlayıcının adresini değiştirir; eski adresi izleyen biçim adreslerini de taşır
// (custom sağlayıcıda openai_base_url/anthropic_base_url BaseURL'den önceliklidir).
func withNewBase(p config.Provider, nb string) config.Provider {
	old := strings.TrimRight(p.BaseURL, "/")
	if strings.TrimRight(p.OpenAIBaseURL, "/") == old {
		p.OpenAIBaseURL = nb
	}
	if strings.TrimRight(p.AnthropicBaseURL, "/") == old {
		p.AnthropicBaseURL = nb
	}
	p.BaseURL = nb
	return p
}

func (s *Server) putProviders(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var body struct {
		Providers []config.Provider `json:"providers"`
	}
	if err := decode(r, &body); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	current := s.App.Config()
	cur := map[string]config.Provider{}
	for _, p := range current.Providers {
		cur[p.ID] = p
	}
	seenID := map[string]bool{}
	for pi, p := range body.Providers {
		if p.ID == "" || p.Name == "" {
			WriteJSON(w, 400, map[string]any{"error": "provider id and name are required"})
			return
		}
		if seenID[p.ID] {
			WriteJSON(w, 400, map[string]any{"error": "duplicate provider " + p.ID})
			return
		}
		seenID[p.ID] = true
		if p.Kind != "anthropic" && p.Kind != "openai" && p.Kind != "google" &&
			p.Kind != "dashscope" && p.Kind != "openrouter" && p.Kind != "lmstudio" && p.Kind != "claudecode" && p.Kind != "custom" {
			WriteJSON(w, 400, map[string]any{"error": "unknown provider kind " + p.Kind})
			return
		}
		if p.AuthStyle != "bearer" && p.AuthStyle != "x-api-key" && p.AuthStyle != "none" {
			WriteJSON(w, 400, map[string]any{"error": "unknown auth style"})
			return
		}
		if p.Enabled && p.BaseURL == "" {
			WriteJSON(w, 400, map[string]any{"error": "enabled provider needs a base URL"})
			return
		}
		old, exists := cur[p.ID]
		if !exists && !providerIDRe.MatchString(p.ID) {
			WriteJSON(w, 400, map[string]any{"error": "provider id must match ^[a-z0-9][a-z0-9._-]{0,63}$"})
			return
		}
		if exists && strings.TrimRight(old.BaseURL, "/") != strings.TrimRight(p.BaseURL, "/") {
			// Adres düzenlendi: eski adrese bağlı biçim adresleri yeni adrese taşınır.
			if strings.TrimRight(p.OpenAIBaseURL, "/") == strings.TrimRight(old.OpenAIBaseURL, "/") && strings.TrimRight(old.OpenAIBaseURL, "/") == strings.TrimRight(old.BaseURL, "/") {
				p.OpenAIBaseURL = p.BaseURL
			}
			if strings.TrimRight(p.AnthropicBaseURL, "/") == strings.TrimRight(old.AnthropicBaseURL, "/") && strings.TrimRight(old.AnthropicBaseURL, "/") == strings.TrimRight(old.BaseURL, "/") {
				p.AnthropicBaseURL = p.BaseURL
			}
			body.Providers[pi] = p
		}
	}
	if err := s.checkProviderSet(current, body.Providers, modeEdit); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	err := s.App.Update(func(c *config.Config) error {
		c.Providers = body.Providers
		return nil
	})
	if err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	s.dropOrphanSecrets(current.Providers, body.Providers)
	s.App.Store.Audit("admin", "providers_update", "")
	if providersWoken(current.Providers, s.App.Config().Providers) {
		s.refreshQuota()
	}
	WriteJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) putProviderKey(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	id := r.PathValue("id")
	cfg := s.App.Config()
	if _, ok := cfg.Provider(id); !ok {
		WriteJSON(w, 404, map[string]any{"error": "provider not found"})
		return
	}
	var body struct {
		APIKey string `json:"api_key"`
	}
	if err := decode(r, &body); err != nil || strings.TrimSpace(body.APIKey) == "" {
		WriteJSON(w, 400, map[string]any{"error": "api_key required"})
		return
	}
	hint, err := s.App.Registry.SetSecret(id, strings.TrimSpace(body.APIKey))
	if err != nil {
		WriteJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	s.App.Store.Audit("admin", "provider_key_set", "provider="+id)
	s.refreshQuota()
	WriteJSON(w, 200, map[string]any{"ok": true, "key_hint": hint})
}

func (s *Server) deleteProviderKey(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	id := r.PathValue("id")
	s.App.Registry.DeleteSecret(id)
	s.App.Store.Audit("admin", "provider_key_deleted", "provider="+id)
	s.refreshQuota()
	WriteJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) testProvider(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	id := r.PathValue("id")
	cfg := s.App.Config()
	p, ok := cfg.Provider(id)
	if !ok {
		WriteJSON(w, 404, map[string]any{"error": "provider not found"})
		return
	}
	// Arayüz düzenlenmiş (henüz kaydedilmemiş) adresi gönderirse onu dene; kaydetme.
	var edit struct {
		BaseURL      string `json:"base_url"`
		AllowPrivate *bool  `json:"allow_private"`
	}
	_ = decodeLimit(r, &edit, 64<<10)
	editable := p.Kind == "custom" || p.Kind == "lmstudio"
	if nb := strings.TrimSpace(edit.BaseURL); nb != "" && strings.TrimRight(nb, "/") != strings.TrimRight(p.BaseURL, "/") {
		if !editable {
			WriteJSON(w, 400, map[string]any{"ok": false, "error": "only custom and LM Studio providers accept an edited address"})
			return
		}
		p = withNewBase(p, nb)
	}
	if edit.AllowPrivate != nil && editable {
		p.AllowPrivate = *edit.AllowPrivate
	}
	if p.Kind == "custom" {
		if err := guard.ValidateUpstreamURL(p.BaseURL, p.AllowPrivate); err != nil {
			WriteJSON(w, 502, map[string]any{"ok": false, "error": "address rejected: " + discoverHint(err)})
			return
		}
	}
	ids, err := s.App.Registry.TestConnectionWith(r.Context(), p)
	if err != nil {
		s.App.Store.Audit("admin", "provider_test_failed", "provider="+id)
		WriteJSON(w, 502, map[string]any{"ok": false, "error": s.withKeyShape(err.Error(), p), "latency_ms": ids})
		return
	}
	if p.Kind == "custom" {
		for _, a := range providerAddrs(p) {
			s.markApproved(p.ID, a)
		}
	}
	added := 0
	discoverErr := ""
	if saved, ok := s.App.Config().Provider(id); ok && (p.Kind == "lmstudio" || p.Kind == "custom") &&
		strings.TrimRight(saved.BaseURL, "/") == strings.TrimRight(p.BaseURL, "/") {
		dr, derr := s.discoverModels(r.Context(), p)
		added = dr.Added
		if derr != nil {
			discoverErr = derr.Error()
		}
	}
	s.App.Store.Audit("admin", "provider_test_ok", "provider="+id)
	out := map[string]any{"ok": true, "latency_ms": ids, "approved": p.Kind == "custom", "models_added": added}
	if discoverErr != "" {
		out["discover_error"] = discoverErr
	}
	WriteJSON(w, 200, out)
}

// discoverModels pulls the OpenAI-compatible /v1/models list into the config so
// a local or custom provider can be used without hand-writing model rows.
// discoverResult: bir keşfin sonucu. Skipped, sağlayıcının sohbet ucunu
// desteklemediği için katalogdan dışarıda bırakılan model sayısıdır.
type discoverResult struct {
	Added   int `json:"added"`
	Skipped int `json:"skipped"`
	Total   int `json:"total"`
}

// withKeyShape, 401/403 hatasına gönderilen anahtarın uzunluğunu ve son dört
// karakterini ekler: eksik yapıştırılmış (ör. "kimlik.gizli" anahtarının yalnız
// kimlik kısmı) ya da başka bir anahtar hemen fark edilir. Anahtarın kendisi yazılmaz.
func (s *Server) withKeyShape(msg string, p config.Provider) string {
	if !strings.Contains(msg, "HTTP 401") && !strings.Contains(msg, "HTTP 403") {
		return msg
	}
	key, _, err := s.App.Registry.Secret(p)
	if err != nil || key == "" {
		return msg
	}
	rs := []rune(key)
	tail := ""
	if len(rs) >= 12 {
		tail = ", sonu …" + string(rs[len(rs)-4:])
	}
	return fmt.Sprintf("%s — gönderilen anahtar: %d karakter%s", msg, len(rs), tail)
}

// discoverHint, keşif hatasına yapılacak işi söyleyen kısa bir açıklama ekler.
func discoverHint(err error) string {
	m := err.Error()
	switch {
	case strings.Contains(m, "plain http is only allowed") || strings.Contains(m, "no allowed address") || strings.Contains(m, "blocked address"):
		return m + " — yerel/özel ağ adresi için sağlayıcıda \"Özel ağa izin ver\" açık olmalı"
	case strings.Contains(m, "HTTP 401") || strings.Contains(m, "HTTP 403"):
		return m + " — API anahtarı eksik veya geçersiz"
	case strings.Contains(m, "HTTP 404"):
		return m + " — bu adres /models listesi sunmuyor olabilir; modelleri elle ekleyin"
	case strings.Contains(m, "has no API key"):
		return m
	}
	return m
}

func (s *Server) discoverModels(ctx context.Context, p config.Provider) (discoverResult, error) {
	var res discoverResult
	discovered, err := s.App.Registry.DiscoverModels(ctx, p.ID)
	if err != nil {
		return res, err
	}
	res.Total = len(discovered)
	// Keşif hangi biçimle yapılıyorsa (ResolveBase) o uç aranır: x-api-key stilli
	// özel sağlayıcı da Anthropic biçimindedir.
	wantEndpoint := "/chat/completions"
	if _, f := p.ResolveBase(core.FormatOpenAI); f == core.FormatAnthropic {
		wantEndpoint = "/messages"
	}
	source := p.SourceURL
	if source == "" {
		source = p.BaseURL
	}
	added, skipped := 0, 0
	err = s.App.Update(func(c *config.Config) error {
		added, skipped = 0, 0
		known := map[string]bool{}
		for _, m := range c.Models {
			if m.ProviderID == p.ID {
				known[m.UpstreamID] = true
			}
		}
		for _, dm := range discovered {
			name := dm.Name
			if name == "" {
				name = dm.ID
			}
			if containsStr(c.RemovedModels[p.ID], dm.ID) {
				continue // kullanıcı sildi; elle eklenene kadar geri gelmez
			}
			if known[dm.ID] {
				// Zaten katalogda: görünen adı sağlayıcıdan gelenle eşitle
				// (etiketleme bu addan türetiliyor).
				for i := range c.Models {
					if c.Models[i].ProviderID == p.ID && c.Models[i].UpstreamID == dm.ID {
						c.Models[i].DisplayName = name
						if c.Models[i].ContextWindow == 0 && dm.Context > 0 {
							c.Models[i].ContextWindow = dm.Context
						}
					}
				}
				continue
			}
			if p.NoAutoAdd {
				continue // sağlayıcıda "yeni modelleri otomatik ekleme" kapalı
			}
			if len(dm.Endpoints) > 0 && !containsStr(dm.Endpoints, wantEndpoint) {
				skipped++
				continue // bu model istenen API biçimini desteklemiyor
			}
			c.Models = append(c.Models, newCatalogModel(c, p, dm.ID, name, dm.Context, source,
				"Discovered from "+p.Name+" /v1/models."))
			known[dm.ID] = true // aynı kimlik listede iki kez gelirse -2 kopya eklenmesin
			added++
		}
		return nil
	})
	if err != nil {
		return res, err // kaydedilemedi: eklendi sayılmaz
	}
	res.Added, res.Skipped = added, skipped
	return res, nil
}

// newCatalogModel, keşfedilen ya da elle eklenen bir model için katalog kaydı üretir.
// Yetenek, kalite ve hız model adından tahmin edilir; fiyat bilinmez (boş).
func newCatalogModel(c *config.Config, p config.Provider, upstreamID, name string, ctxWindow int64, source, note string) core.Model {
	// 0 = bağlam bilinmiyor: yönlendirici eleme yapmaz (uydurma 32K büyük istekleri eliyordu).
	if ctxWindow < 0 {
		ctxWindow = 0
	}
	maxOut := int64(8_192)
	if ctxWindow > 0 && ctxWindow < maxOut {
		maxOut = ctxWindow
	}
	quality, speed := config.ClassifyModel(upstreamID + " " + name)
	caps := []string{core.CapText}
	if p.Kind == "custom" || p.Kind == "openai" || p.Kind == "google" ||
		p.Kind == "dashscope" || p.Kind == "openrouter" {
		caps = append(caps, core.CapTools, core.CapThinking, core.CapCaching)
	}
	caps = config.UnionCaps(caps, config.InferMediaCaps(upstreamID+" "+name)...)
	return core.Model{
		ID: c.UniqueModelID(p.ID, upstreamID), ProviderID: p.ID, UpstreamID: upstreamID,
		DisplayName: name, ContextWindow: ctxWindow, MaxOutput: maxOut,
		Capabilities: caps, Quality: quality, Speed: speed,
		Enabled: true, SourceURL: source, VerifiedAt: config.VerifiedAt,
		Price: core.Price{}, Notes: note,
	}
}

// unremoveModel, modeli sağlayıcının "silinenler" listesinden çıkarır.
func unremoveModel(c *config.Config, providerID, upstreamID string) {
	list := c.RemovedModels[providerID]
	kept := make([]string, 0, len(list))
	for _, u := range list {
		if u != upstreamID {
			kept = append(kept, u)
		}
	}
	if len(kept) == 0 {
		delete(c.RemovedModels, providerID)
	} else {
		c.RemovedModels[providerID] = kept
	}
}

// removeCatalogModel, modeli katalogdan tamamen siler: bütün yönlendirmelerden ve
// kural zincirlerinden çıkarır, sağlayıcının "silinenler" listesine yazar; böylece
// "Modelleri getir" ve otomatik keşif onu geri eklemez. Elle ekleme listeden çıkarır.
func (s *Server) removeCatalogModel(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var body struct {
		ID string `json:"id"`
	}
	if err := decode(r, &body); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	var gone core.Model
	found := false
	for _, m := range s.App.Config().Models {
		if m.ID == body.ID {
			gone, found = m, true
			break
		}
	}
	if !found {
		WriteJSON(w, 404, map[string]any{"error": "model bulunamadı"})
		return
	}
	if p, ok := s.App.Config().Provider(gone.ProviderID); ok && p.Kind == "claudecode" {
		WriteJSON(w, 400, map[string]any{"error": "Claude Code köprüsünün modelleri köprüden gelir, silinemez"})
		return
	}
	var routes []string
	err := s.App.Update(func(c *config.Config) error {
		kept := make([]core.Model, 0, len(c.Models))
		for _, m := range c.Models {
			if m.ID != gone.ID {
				kept = append(kept, m)
			}
		}
		c.Models = kept
		routes = pruneModel(c, gone.ID)
		for _, rl := range c.Routing.Rules {
			if rl.Primary == gone.ID { // yedeği olmayan kuralın tek modeli
				return fmt.Errorf("%s/%s kuralı yalnız bu modeli kullanıyor; önce kuralı değiştirin", rl.Task, rl.Tier)
			}
		}
		if c.RemovedModels == nil {
			c.RemovedModels = map[string][]string{}
		}
		if !containsStr(c.RemovedModels[gone.ProviderID], gone.UpstreamID) {
			c.RemovedModels[gone.ProviderID] = append(c.RemovedModels[gone.ProviderID], gone.UpstreamID)
		}
		return nil
	})
	if err != nil {
		WriteJSON(w, 409, map[string]any{"error": err.Error()})
		return
	}
	s.App.Store.Audit("admin", "model_remove", "provider="+gone.ProviderID+" model="+gone.UpstreamID)
	WriteJSON(w, 200, map[string]any{"ok": true, "routes": routes})
}

// hideCatalogModel, modeli yönlendirme listesinden gizler ve kullanıma kapatır: model
// bütün yönlendirmelerden ve kural zincirlerinden çıkar (hangi yönlendirmelerde olduğu
// saklanır) ama katalogda kalır; keşif onu geri eklemez. unhideCatalogModel açar ve
// özel yönlendirmelerine geri koyar.
func (s *Server) hideCatalogModel(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var body struct {
		ID string `json:"id"`
	}
	if err := decode(r, &body); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	var target core.Model
	found := false
	for _, m := range s.App.Config().Models {
		if m.ID == body.ID {
			target, found = m, true
			break
		}
	}
	if !found {
		WriteJSON(w, 404, map[string]any{"error": "model bulunamadı"})
		return
	}
	var routes []string
	err := s.App.Update(func(c *config.Config) error {
		for i := range c.Models {
			if c.Models[i].ID == target.ID {
				// Sağlık kontrolü AutoDisabled modeli kendiliğinden açar; gizli model açılmamalı.
				c.Models[i].Enabled, c.Models[i].AutoDisabled, c.Models[i].Hidden = false, false, true
			}
		}
		routes = pruneModel(c, target.ID)
		for _, rl := range c.Routing.Rules {
			if rl.Primary == target.ID { // yedeği olmayan kuralın tek modeli
				return fmt.Errorf("%s/%s kuralı yalnız bu modeli kullanıyor; önce kuralı değiştirin", rl.Task, rl.Tier)
			}
		}
		return nil
	})
	if err != nil {
		WriteJSON(w, 409, map[string]any{"error": err.Error()})
		return
	}
	s.recordPruned(map[string][]string{target.ID: routes})
	s.App.Store.Audit("admin", "model_hide", "provider="+target.ProviderID+" model="+target.UpstreamID)
	WriteJSON(w, 200, map[string]any{"ok": true, "routes": routes})
}

// setModelFree, modelin "ücretsiz" işaretini koyar ya da kaldırır (router.CostClass).
func (s *Server) setModelFree(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var body struct {
		ID   string `json:"id"`
		Free bool   `json:"free"`
	}
	if err := decode(r, &body); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	found := false
	err := s.App.Update(func(c *config.Config) error {
		for i := range c.Models {
			if c.Models[i].ID == body.ID {
				c.Models[i].Free, found = body.Free, true
			}
		}
		if !found {
			return fmt.Errorf("model bulunamadı")
		}
		return nil
	})
	if err != nil {
		code := 400
		if !found {
			code = 404
		}
		WriteJSON(w, code, map[string]any{"error": err.Error()})
		return
	}
	s.App.Store.Audit("admin", "model_free", fmt.Sprintf("model=%s free=%t", body.ID, body.Free))
	WriteJSON(w, 200, map[string]any{"ok": true})
}

// unhideCatalogModel, gizli modeli açar ve gizlenirken çıkarıldığı özel yönlendirmelere
// (hâlâ varsa) geri ekler. Eski kural zincirleri geri yüklenmez.
func (s *Server) unhideCatalogModel(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var body struct {
		ID string `json:"id"`
	}
	if err := decode(r, &body); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	var target core.Model
	found := false
	for _, m := range s.App.Config().Models {
		if m.ID == body.ID {
			target, found = m, true
			break
		}
	}
	if !found {
		WriteJSON(w, 404, map[string]any{"error": "model bulunamadı"})
		return
	}
	if !target.Hidden {
		WriteJSON(w, 409, map[string]any{"error": "model gizli değil"})
		return
	}
	var want []string
	for _, e := range s.loadPruned() {
		if e.Model == target.ID {
			want = e.Routes
		}
	}
	restored := []string{}
	err := s.App.Update(func(c *config.Config) error {
		for i := range c.Models {
			if c.Models[i].ID == target.ID {
				c.Models[i].Hidden, c.Models[i].Enabled = false, true
			}
		}
		restored = append(restored, restoreToRoutes(c, target.ID, want)...)
		return nil
	})
	if err != nil {
		WriteJSON(w, 409, map[string]any{"error": err.Error()})
		return
	}
	s.dropPruned(map[string]bool{target.ID: true})
	s.App.Store.Audit("admin", "model_unhide", "provider="+target.ProviderID+" model="+target.UpstreamID)
	WriteJSON(w, 200, map[string]any{"ok": true, "routes": restored})
}

// addProviderModel, sağlayıcının model listesinde bulunmayan bir modeli elle ekler
// (ör. /models uç noktası olmayan sunucular, listede çıkmayan yeni modeller).
func (s *Server) addProviderModel(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	id := r.PathValue("id")
	var body struct {
		UpstreamID  string `json:"upstream_id"`
		DisplayName string `json:"display_name"`
	}
	if err := decode(r, &body); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	up := strings.TrimSpace(body.UpstreamID)
	name := strings.TrimSpace(body.DisplayName)
	if up == "" || len(up) > 200 || len(name) > 200 || strings.IndexFunc(up, func(r rune) bool { return r <= ' ' || r == 0x7f }) >= 0 {
		WriteJSON(w, 400, map[string]any{"error": "model kimliği gerekli: boşluksuz, en çok 200 karakter (ör. gpt-5-mini)"})
		return
	}
	if name == "" {
		name = up
	}
	p, ok := s.App.Config().Provider(id)
	if !ok {
		WriteJSON(w, 404, map[string]any{"error": "provider not found"})
		return
	}
	if p.Kind == "claudecode" {
		WriteJSON(w, 400, map[string]any{"error": "Claude Code köprüsünün modelleri köprüden gelir, elle eklenemez"})
		return
	}
	source := p.SourceURL
	if source == "" {
		source = p.BaseURL
	}
	var added core.Model
	err := s.App.Update(func(c *config.Config) error {
		for _, m := range c.Models {
			if m.ProviderID == id && m.UpstreamID == up {
				if m.Hidden {
					return fmt.Errorf("%s zaten kayıtlı ama gizli; Gizlenenler bölümünden geri getirin", up)
				}
				if !m.Enabled {
					return fmt.Errorf("%s zaten kayıtlı ama kapalı; Gelişmiş bölümündeki model tablosundan açın", up)
				}
				return fmt.Errorf("%s zaten kayıtlı", up)
			}
		}
		added = newCatalogModel(c, p, up, name, 0, source, "Added manually.")
		c.Models = append(c.Models, added)
		unremoveModel(c, id, up)
		return nil
	})
	if err != nil {
		WriteJSON(w, 409, map[string]any{"error": err.Error()})
		return
	}
	s.App.Store.Audit("admin", "provider_model_add", "provider="+id+" model="+up)
	WriteJSON(w, 200, map[string]any{"ok": true, "model": added})
}

// discoverProviderModels, sağlayıcının /v1/models listesini katalogua aktarır.
func (s *Server) discoverProviderModels(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	id := r.PathValue("id")
	cfg := s.App.Config()
	p, ok := cfg.Provider(id)
	if !ok {
		WriteJSON(w, 404, map[string]any{"error": "provider not found"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	p.NoAutoAdd = false // elle keşif bu ayardan etkilenmez
	res, err := s.discoverModels(ctx, p)
	if err != nil {
		WriteJSON(w, 502, map[string]any{"error": discoverHint(err)})
		return
	}
	s.App.Store.Audit("admin", "provider_discover", "provider="+id)
	WriteJSON(w, 200, map[string]any{"ok": true, "added": res.Added, "skipped": res.Skipped, "total": res.Total})
}

// deleteProvider removes a user-added provider, or resets a built-in provider
// to its unconfigured state so it falls back into the "other providers" group.
func (s *Server) deleteProvider(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	id := r.PathValue("id")
	cfg := s.App.Config()
	p, ok := cfg.Provider(id)
	if !ok {
		WriteJSON(w, 404, map[string]any{"error": "provider not found"})
		return
	}
	def, hasDefault := config.Default().Provider(id)
	// removeModels, sağlayıcının modellerini kataloğdan çıkarır ve özel
	// yönlendirmelerden/kural zincirlerinden temizler.
	removeModels := func(c *config.Config) error {
		var dropped []string
		kept := make([]core.Model, 0, len(c.Models))
		for _, m := range c.Models {
			if m.ProviderID == id {
				dropped = append(dropped, m.ID)
				continue
			}
			kept = append(kept, m)
		}
		c.Models = kept
		delete(c.RemovedModels, id)
		for _, mid := range dropped {
			pruneModel(c, mid)
		}
		have := map[string]bool{}
		for _, m := range c.Models {
			have[m.ID] = true
		}
		for _, rl := range c.Routing.Rules {
			if !have[rl.Primary] {
				return fmt.Errorf("rule %s/%s uses only models of this provider; change the rule first", rl.Task, rl.Tier)
			}
		}
		return nil
	}
	err := s.App.Update(func(c *config.Config) error {
		if p.Kind == "custom" {
			if err := removeModels(c); err != nil {
				return err
			}
			keptProviders := make([]config.Provider, 0, len(c.Providers))
			for _, x := range c.Providers {
				if x.ID != id {
					keptProviders = append(keptProviders, x)
				}
			}
			c.Providers = keptProviders
			return nil
		}
		for i := range c.Providers {
			q := &c.Providers[i]
			if q.ID != id {
				continue
			}
			q.Enabled = false
			q.EnvVar = ""
			if q.Kind == "lmstudio" {
				q.BaseURL = ""
				q.OpenAIBaseURL = ""
				q.AnthropicBaseURL = ""
				if err := removeModels(c); err != nil {
					return err
				}
			} else if hasDefault {
				q.Enabled = def.Enabled
				q.BaseURL = def.BaseURL
				q.OpenAIBaseURL = def.OpenAIBaseURL
				q.AnthropicBaseURL = def.AnthropicBaseURL
				q.Servers = def.Servers
				q.ExtraHeaders = def.ExtraHeaders
				q.SessionHeader = def.SessionHeader
			}
			break
		}
		return nil
	})
	if err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	s.App.Registry.DeleteSecret(id)
	s.clearApprovals(id)
	s.App.Store.Audit("admin", "provider_reset", "provider="+id)
	WriteJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) clearApprovals(providerID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	prefix := providerID + "|"
	for k := range s.approvals {
		if strings.HasPrefix(k, prefix) {
			delete(s.approvals, k)
		}
	}
}

func (s *Server) getModels(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	cfg := s.App.Config()
	now := time.Now()
	type mv struct {
		core.Model
		Stale bool `json:"stale"`
	}
	var out []mv
	for _, m := range cfg.Models {
		out = append(out, mv{Model: m, Stale: m.StaleAt(now, 30*24*time.Hour)})
	}
	WriteJSON(w, 200, map[string]any{"models": out})
}

func (s *Server) putModels(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var body struct {
		Models []core.Model `json:"models"`
	}
	if err := decode(r, &body); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	err := s.App.Update(func(c *config.Config) error {
		free := map[string]bool{}
		for _, m := range c.Models {
			free[m.ID] = m.Free
		}
		for i := range body.Models {
			// "ücretsiz" işareti yalnız models/free ucundan değişir; bayat tablo onu silmesin.
			if f, ok := free[body.Models[i].ID]; ok {
				body.Models[i].Free = f
			}
			if body.Models[i].Enabled { // tabloda açılan model artık gizli sayılmaz
				body.Models[i].Hidden = false
			}
		}
		c.Models = body.Models
		return nil
	})
	if err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	s.App.Store.Audit("admin", "models_update", "")
	WriteJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) getRouting(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	cfg := s.App.Config()
	type modelRef struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Quality  string `json:"quality"`
		Provider string `json:"provider"`
	}
	var refs []modelRef
	for _, m := range cfg.Models {
		refs = append(refs, modelRef{ID: m.ID, Name: m.DisplayName, Quality: m.Quality, Provider: m.ProviderID})
	}
	WriteJSON(w, 200, map[string]any{"routing": cfg.Routing, "models": refs, "tasks": core.Tasks, "tiers": core.Tiers})
}

func validRouting(rt config.Routing) error {
	seen := map[string]bool{}
	for _, r := range rt.Rules {
		if core.TierRank(r.Tier) < 0 {
			return fmt.Errorf("invalid tier %q", r.Tier)
		}
		if !containsStr(core.Tasks, r.Task) {
			return fmt.Errorf("invalid task %q", r.Task)
		}
		k := r.Task + "/" + r.Tier
		if seen[k] {
			return fmt.Errorf("duplicate route %s", k)
		}
		seen[k] = true
	}
	for _, t := range core.Tasks {
		for _, tier := range core.Tiers {
			if !seen[t+"/"+tier] {
				return fmt.Errorf("missing route %s/%s", t, tier)
			}
		}
	}
	names := map[string]bool{}
	for _, r := range rt.Routes {
		if !config.ValidRouteName(r.Name) {
			return fmt.Errorf("yönlendirme adı geçersiz: %q", r.Name)
		}
		if names[r.Name] {
			return fmt.Errorf("yinelenen yönlendirme: %q", r.Name)
		}
		names[r.Name] = true
	}
	return nil
}

// hiddenInRouting, yönlendirmede geçen ilk gizli modelin kimliğini döner (yoksa "").
func hiddenInRouting(c *config.Config, rt config.Routing) string {
	hidden := map[string]bool{}
	for _, m := range c.Models {
		if m.Hidden {
			hidden[m.ID] = true
		}
	}
	if len(hidden) == 0 {
		return ""
	}
	for _, r := range rt.Routes {
		for _, id := range r.Models {
			if hidden[id] {
				return id
			}
		}
	}
	for _, r := range rt.Rules {
		if hidden[r.Primary] {
			return r.Primary
		}
		for _, id := range r.Fallbacks {
			if hidden[id] {
				return id
			}
		}
	}
	return ""
}

func (s *Server) putRouting(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var rt config.Routing
	if err := decode(r, &rt); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	if err := validRouting(rt); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	if id := hiddenInRouting(s.App.Config(), rt); id != "" {
		// eski bir taslak (başka bir istemcide açık kalmış) gizlenen modeli geri getirmesin
		WriteJSON(w, 409, map[string]any{"error": "model gizli, yönlendirmeye eklenemez: " + id + " (önce geri getirin ya da taslaktan çıkarın)"})
		return
	}
	err := s.App.Update(func(c *config.Config) error {
		c.Routing = rt
		return nil
	})
	if err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	if b, err := json.Marshal(rt); err == nil {
		_ = s.App.Store.SaveRules(string(b), "routing update via UI")
	}
	s.App.Store.Audit("admin", "routing_update", "")
	WriteJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) getBudget(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	cfg := s.App.Config()
	WriteJSON(w, 200, map[string]any{"budget": cfg.Budget, "snapshot": s.App.Budget.Snapshot(budgetLimits(cfg))})
}

func (s *Server) putBudget(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var b config.Budget
	if err := decode(r, &b); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	err := s.App.Update(func(c *config.Config) error {
		c.Budget = b
		return nil
	})
	if err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	s.App.Store.Audit("admin", "budget_update", "")
	WriteJSON(w, 200, map[string]any{"ok": true})
}

func containsStr(xs []string, v string) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}
