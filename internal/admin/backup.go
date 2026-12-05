package admin

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/store"
)

// backupFile, tek dosyada taşınabilir tam yapılandırma.
// Sağlayıcı anahtarları ve kişi anahtarları DAHİL edilir: dosya gizli bilgi
// içerir, yalnız güvenli bir yerde saklanmalıdır.
type backupFile struct {
	Format     string         `json:"format"`
	ExportedAt string         `json:"exported_at"`
	Version    int            `json:"version"`
	Config     *config.Config `json:"config"`
	// Secrets: eski sürümlerin kasa şifreli alanı. Yalnız aynı makinede
	// (aynı master.key) çözülebilir; yeni sürümler bunu yazmaz, okumayı
	// sürdürür.
	Secrets map[string]string `json:"provider_secrets,omitempty"`
	// ProviderKeys: düz API anahtarları. Dosya başka bir makineye taşınabilsin
	// diye gereklidir; hedef makinede yeniden şifrelenir (kasa veya keyring).
	// Dosya gizli bilgi içerir — yalnız güvenli bir yerde saklanmalıdır.
	ProviderKeys map[string]string `json:"provider_keys,omitempty"`
	People       []backupPerson    `json:"people,omitempty"`
}

type backupPerson struct {
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	Kind            string    `json:"kind"`
	KeyHash         string    `json:"key_hash"`
	KeyPrefix       string    `json:"key_prefix"`
	PublicKey       string    `json:"public_key,omitempty"`
	AllowedModels   []string  `json:"allowed_models"`
	DailyRequests   int64     `json:"daily_requests"`
	MonthlyRequests int64     `json:"monthly_requests"`
	DailyTokens     int64     `json:"daily_tokens"`
	MonthlyTokens   int64     `json:"monthly_tokens"`
	ResetInterval   string    `json:"reset_interval"`
	ExpiresAt       time.Time `json:"expires_at,omitempty"`
	RateLimitPerMin int       `json:"rate_limit_per_min"`
	MaxConcurrency  int       `json:"max_concurrency"`
	Disabled        bool      `json:"disabled"`
	CreatedAt       time.Time `json:"created_at"`
}

// exportConfig, tüm yapılandırmayı tek JSON dosyası olarak indirir.
func (s *Server) exportConfig(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	cfg := s.App.Config()
	out := backupFile{
		Format:       "tekno-llm-router-backup",
		ExportedAt:   time.Now().UTC().Format(time.RFC3339),
		Version:      2,
		Config:       cfg,
		ProviderKeys: map[string]string{},
	}
	// Anahtarlar düz olarak yazılır: kasa şifreli metin başka makinede
	// çözülemez (her makinenin master.key'i farklıdır) ve keyring'deki
	// anahtarlar hiç okunamıyordu. Hedef makine bunları kendi kasasına
	// yeniden şifreleyerek yazar.
	for _, p := range cfg.Providers {
		plain, source, err := s.App.Registry.Secret(p)
		if err != nil || plain == "" || source == "missing" {
			continue
		}
		out.ProviderKeys[p.ID] = plain
	}
	people, err := s.App.Store.ListPeople()
	if err != nil {
		WriteJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	for _, p := range people {
		out.People = append(out.People, backupPerson{
			ID: p.ID, Name: p.Name, Kind: p.Kind, KeyHash: p.KeyHash, KeyPrefix: p.KeyPrefix,
			PublicKey: p.PublicKey, AllowedModels: p.AllowedModels,
			DailyRequests: p.DailyRequests, MonthlyRequests: p.MonthlyRequests,
			DailyTokens: p.DailyTokens, MonthlyTokens: p.MonthlyTokens,
			ResetInterval: p.ResetInterval, ExpiresAt: p.ExpiresAt,
			RateLimitPerMin: p.RateLimitPerMin, MaxConcurrency: p.MaxConcurrency,
			Disabled: p.Disabled, CreatedAt: p.CreatedAt,
		})
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		WriteJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	name := "tekno-llm-router-" + time.Now().UTC().Format("20060102-150405") + ".json"
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.WriteHeader(200)
	_, _ = w.Write(b)
	s.App.Store.Audit("admin", "config_export", "")
}

// importConfig, dışa aktarılmış dosyayı geri yükler.
// mode=merge: yalnız dosyadaki kayıtlar eklenir/güncellenir, diğerleri korunur.
// mode=replace: yapılandırma dosyadaki hâle getirilir.
func (s *Server) importConfig(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var body struct {
		Mode    string     `json:"mode"`
		Payload backupFile `json:"payload"`
	}
	if err := decode(r, &body); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	if body.Payload.Format != "tekno-llm-router-backup" || body.Payload.Config == nil {
		WriteJSON(w, 400, map[string]any{"error": "geçersiz yedek dosyası (format/uyum)"})
		return
	}
	next := body.Payload.Config
	if err := next.Validate(); err != nil {
		WriteJSON(w, 400, map[string]any{"error": "yedek doğrulanamadı: " + err.Error()})
		return
	}

	var err error
	if body.Mode == "merge" {
		err = s.App.Update(func(c *config.Config) error {
			mergeConfig(c, next)
			return nil
		})
	} else {
		err = s.App.Update(func(c *config.Config) error {
			*c = *next
			return nil
		})
	}
	if err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}

	restoredSecrets := 0
	// Yeni biçim: düz anahtarlar hedef makinenin kendi kasasına/keyring'ine
	// yeniden yazılır. Böylece yedek başka bir makinede de çalışır.
	for id, plain := range body.Payload.ProviderKeys {
		if plain == "" {
			continue
		}
		if _, err := s.App.Registry.SetSecret(id, plain); err == nil {
			restoredSecrets++
		}
	}
	// Eski biçim: aynı makinede alınmış kasa şifreli metin.
	for id, ct := range body.Payload.Secrets {
		if ct == "" {
			continue
		}
		if err := s.App.Store.SetProviderSecret(id, ct, "imported"); err == nil {
			restoredSecrets++
		}
	}
	restoredPeople := 0
	for _, p := range body.Payload.People {
		if p.KeyHash == "" {
			continue
		}
		err := s.App.Store.CreatePerson(storePersonFromBackup(p), p.KeyHash)
		if err == nil {
			restoredPeople++
			continue
		}
		// zaten varsa anahtarı güncelle
		if _, ok, _ := s.App.Store.PersonByID(p.ID); ok {
			if err := s.App.Store.ResetPersonKey(p.ID, p.KeyHash, p.KeyPrefix); err == nil {
				restoredPeople++
			}
		}
	}
	s.App.Store.Audit("admin", "config_import", fmt.Sprintf("mode=%s providers=%d people=%d", body.Mode, restoredSecrets, restoredPeople))
	WriteJSON(w, 200, map[string]any{
		"ok": true, "providers": restoredSecrets, "people": restoredPeople, "mode": body.Mode,
	})
}

// mergeConfig, dosyadaki sağlayıcı/modelleri mevcut yapılandırmaya ekler.
// Aynı ID varsa dosyadaki değer kazanır; dosyada olmayanlar korunur.
func mergeConfig(dst, src *config.Config) {
	provIdx := map[string]int{}
	for i, p := range dst.Providers {
		provIdx[p.ID] = i
	}
	for _, p := range src.Providers {
		if i, ok := provIdx[p.ID]; ok {
			dst.Providers[i] = p
		} else {
			provIdx[p.ID] = len(dst.Providers)
			dst.Providers = append(dst.Providers, p)
		}
	}
	modelIdx := map[string]int{}
	for i, m := range dst.Models {
		modelIdx[m.ID] = i
	}
	for _, m := range src.Models {
		if i, ok := modelIdx[m.ID]; ok {
			dst.Models[i] = m
		} else {
			dst.Models = append(dst.Models, m)
		}
	}
	routeIdx := map[string]int{}
	for i, r := range dst.Routing.Routes {
		routeIdx[r.Name] = i
	}
	for _, r := range src.Routing.Routes {
		if i, ok := routeIdx[r.Name]; ok {
			dst.Routing.Routes[i] = r
		} else {
			dst.Routing.Routes = append(dst.Routing.Routes, r)
		}
	}
	dst.Routing.Rules = src.Routing.Rules
	dst.Routing.AllowModels = src.Routing.AllowModels
	dst.Routing.DenyModels = src.Routing.DenyModels
}

// storePersonFromBackup, yedekteki kişi kaydını store tipine çevirir.
// Anahtar ÖZETİ olduğu gibi taşınır; düz anahtar hiçbir zaman dosyada yoktur.
func storePersonFromBackup(p backupPerson) store.Person {
	return store.Person{
		ID: p.ID, Name: p.Name, Kind: p.Kind, KeyPrefix: p.KeyPrefix,
		PublicKey: p.PublicKey, AllowedModels: p.AllowedModels,
		DailyRequests: p.DailyRequests, MonthlyRequests: p.MonthlyRequests,
		DailyTokens: p.DailyTokens, MonthlyTokens: p.MonthlyTokens,
		ResetInterval: p.ResetInterval, ExpiresAt: p.ExpiresAt,
		RateLimitPerMin: p.RateLimitPerMin, MaxConcurrency: p.MaxConcurrency,
		Disabled: p.Disabled, CreatedAt: p.CreatedAt,
	}
}
