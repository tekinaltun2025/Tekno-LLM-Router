package admin

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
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
// mode zorunludur; başka değer 400 döner. Sağlayıcı adresleri, köprü ve paylaşım
// ayarları arayüzden kaydetmeyle aynı güvenlik denetimlerinden geçer.
func (s *Server) importConfig(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var body struct {
		Mode    string     `json:"mode"`
		Payload backupFile `json:"payload"`
	}
	if err := decode(r, &body); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	if body.Mode != "merge" && body.Mode != "replace" {
		WriteJSON(w, 400, map[string]any{"error": `mode is required and must be "merge" or "replace"`})
		return
	}
	if body.Payload.Format != "tekno-llm-router-backup" || body.Payload.Config == nil {
		WriteJSON(w, 400, map[string]any{"error": "geçersiz yedek dosyası (format/uyum)"})
		return
	}
	next := body.Payload.Config
	check := next
	if body.Mode == "merge" {
		// Başvurulan yönlendirme dosyada değil, mevcut yapılandırmada olabilir;
		// hangisinin alınacağına mergeConfig karar verir.
		check = next.Clone()
		check.ClearDanglingRoutes()
	}
	if err := check.Validate(); err != nil {
		WriteJSON(w, 400, map[string]any{"error": "yedek doğrulanamadı: " + err.Error()})
		return
	}

	cur := s.App.Config()
	var warnings []string
	// result: içe aktarma sonrası beklenen yapılandırma (denetimler bunun üzerinde).
	result := next
	if body.Mode == "merge" {
		result = cur.Clone()
		mergeConfig(result, next)
	}
	if err := checkConnect(result.Connect); err != nil {
		WriteJSON(w, 400, map[string]any{"error": "yedek reddedildi: " + err.Error()})
		return
	}
	if err := s.checkProviderSet(cur, result.Providers, modeImport); err != nil {
		WriteJSON(w, 400, map[string]any{"error": "yedek reddedildi: " + err.Error()})
		return
	}
	if body.Mode == "replace" {
		norm := next.Clone()
		norm.Normalize()
		if !reflect.DeepEqual(cur.Sharing, norm.Sharing) {
			active, _ := s.App.Store.CountPeople(false)
			for _, p := range body.Payload.People {
				if p.KeyHash == "" || p.Disabled || (!p.ExpiresAt.IsZero() && p.ExpiresAt.Before(time.Now())) {
					continue
				}
				if ex, exists, _ := s.App.Store.PersonByID(p.ID); !exists || ex.Deleted {
					active++
				}
			}
			if err := checkSharing(norm.Sharing, active); err != nil {
				// Bu makinede geçersiz paylaşım ayarı (ağ arayüzü, TLS dosyaları, kişi yok):
				// açık bırakmak yerine kapatılır.
				next.Sharing.Mode = "off"
				warnings = append(warnings, "paylaşım ayarı bu makinede geçersiz ("+err.Error()+"); paylaşım kapatıldı")
			}
		}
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
	if body.Mode == "replace" {
		s.dropOrphanSecrets(cur.Providers, next.Providers)
	}

	final := s.App.Config()
	inFinal := func(id string) bool { _, ok := final.Provider(id); return ok }
	restoredSecrets := 0
	// Yeni biçim: düz anahtarlar hedef makinenin kendi kasasına/keyring'ine
	// yeniden yazılır. Böylece yedek başka bir makinede de çalışır.
	for id, plain := range body.Payload.ProviderKeys {
		if plain == "" || !inFinal(id) {
			continue
		}
		if _, err := s.App.Registry.SetSecret(id, plain); err != nil {
			warnings = append(warnings, "sağlayıcı anahtarı yazılamadı: "+id+": "+err.Error())
			continue
		}
		restoredSecrets++
	}
	// Eski biçim: aynı makinede alınmış kasa şifreli metin.
	for id, ct := range body.Payload.Secrets {
		if ct == "" || !inFinal(id) {
			continue
		}
		if err := s.App.Store.SetProviderSecret(id, ct, "imported"); err != nil {
			warnings = append(warnings, "sağlayıcı anahtarı yazılamadı: "+id+": "+err.Error())
			continue
		}
		restoredSecrets++
	}
	restoredPeople, skippedPeople := 0, 0
	for _, p := range body.Payload.People {
		if p.KeyHash == "" {
			continue
		}
		// Mevcut kişiye dokunulmaz: ne anahtarı ne alanları ne de iptal durumu değişir.
		if ex, exists, err := s.App.Store.PersonByID(p.ID); err != nil {
			warnings = append(warnings, "kişi okunamadı: "+p.ID+": "+err.Error())
			continue
		} else if exists && !ex.Deleted {
			skippedPeople++
			continue
		}
		// Yedekteki kişi hiçbir zaman "silinmiş" değildir: aynı kimlik/özetle silinmiş
		// satır varsa kalıcı silinip yedekteki kayıt geri yüklenir.
		_ = s.App.Store.PurgeDeletedPerson(p.ID, p.KeyHash)
		if err := s.App.Store.CreatePerson(storePersonFromBackup(p), p.KeyHash); err != nil {
			warnings = append(warnings, "kişi eklenemedi: "+p.ID+": "+err.Error())
			continue
		}
		restoredPeople++
	}
	// Anahtarlar geri yazıldıktan sonra sorulur.
	if providersWoken(cur.Providers, final.Providers) || restoredSecrets > 0 {
		s.refreshQuota()
	}
	s.App.Store.Audit("admin", "config_import", fmt.Sprintf("mode=%s providers=%d people=%d skipped=%d", body.Mode, restoredSecrets, restoredPeople, skippedPeople))
	out := map[string]any{
		"ok": true, "providers": restoredSecrets, "people": restoredPeople, "people_skipped": skippedPeople, "mode": body.Mode,
	}
	if len(warnings) > 0 {
		out["warnings"] = warnings
	}
	WriteJSON(w, 200, out)
}

// mergeConfig, dosyadaki sağlayıcı/modelleri mevcut yapılandırmaya ekler.
// Aynı ID varsa dosyadaki değer kazanır; dosyada olmayanlar korunur.
// Yedekte boş olan kurallar/izin/yasak listeleri mevcut olanı ezmez.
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
			modelIdx[m.ID] = len(dst.Models)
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
			routeIdx[r.Name] = len(dst.Routing.Routes)
			dst.Routing.Routes = append(dst.Routing.Routes, r)
		}
	}
	// Kurallar görev/kademe anahtarıyla: yedekteki kural varsa değiştirir, yoksa eklenir.
	ruleIdx := map[string]int{}
	for i, r := range dst.Routing.Rules {
		ruleIdx[r.Task+"/"+r.Tier] = i
	}
	for _, r := range src.Routing.Rules {
		k := r.Task + "/" + r.Tier
		if i, ok := ruleIdx[k]; ok {
			dst.Routing.Rules[i] = r
		} else {
			ruleIdx[k] = len(dst.Routing.Rules)
			dst.Routing.Rules = append(dst.Routing.Rules, r)
		}
	}
	// Yedek/arka plan yönlendirmesi yalnız mevcut değer boşsa ve ad birleşimde varsa alınır.
	take := func(cur *string, v string) {
		if _, ok := dst.CustomRoute(v); *cur == "" && ok {
			*cur = v
		}
	}
	take(&dst.Routing.ExplicitFallbackRoute, src.Routing.ExplicitFallbackRoute)
	take(&dst.Routing.BackgroundRoute, src.Routing.BackgroundRoute)
	dst.Routing.AllowModels = unionStrings(dst.Routing.AllowModels, src.Routing.AllowModels)
	dst.Routing.DenyModels = unionStrings(dst.Routing.DenyModels, src.Routing.DenyModels)
}

// unionStrings, a'nın sırasını koruyup b'deki yeni öğeleri sona ekler.
func unionStrings(a, b []string) []string {
	if len(b) == 0 {
		return a
	}
	seen := make(map[string]bool, len(a))
	for _, x := range a {
		seen[x] = true
	}
	out := append([]string(nil), a...)
	for _, x := range b {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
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
