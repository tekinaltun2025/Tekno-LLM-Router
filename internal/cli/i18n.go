package cli

import "fmt"

// Translator, seçili dilde metin verir. Diller: "tr" ve "en"; bilinmeyen dil "en"dir.
type Translator struct{ lang string }

// NewTranslator, dil için çevirmen kurar.
func NewTranslator(lang string) Translator {
	if lang != "tr" {
		lang = "en"
	}
	return Translator{lang: lang}
}

// Lang, etkin dil kodunu verir.
func (t Translator) Lang() string { return t.lang }

// T, anahtarın metnini verir; args varsa fmt.Sprintf ile biçimler. Anahtar
// sözlükte yoksa (ya da seçili dilde eksikse) anahtarın kendisi döner.
func (t Translator) T(key string, args ...any) string {
	d := dictEN
	if t.lang == "tr" {
		d = dictTR
	}
	s, ok := d[key]
	if !ok {
		return key
	}
	if len(args) > 0 {
		return fmt.Sprintf(s, args...)
	}
	return s
}

var dictTR = map[string]string{
	// hatalar ve genel
	"err_usage":               "Kullanım hatası",
	"err_try_help":            "Yardım için: llm-router help",
	"err_error":               "Hata",
	"err_login":               "Giriş başarısız",
	"err_unreachable":         "Yönlendirici %s adresinde çalışmıyor; `llm-router` ile başlatın.",
	"err_retry_after":         "%d saniye sonra yeniden deneyin.",
	"err_unknown_command":     "bilinmeyen komut: %s",
	"err_unknown_sub":         "%s için bilinmeyen alt komut: %s",
	"err_confirm_needed":      "onay gerekiyor: terminal yok, --yes ekleyin",
	"err_cancelled":           "iptal edildi",
	"err_no_terminal":         "bu işlem için etkileşimli bir terminal gerekir",
	"err_key_not_found":       "böyle bir anahtar yok: %s",
	"err_key_ambiguous":       "ad birden çok anahtarla eşleşiyor: %s (kimlik kullanın)",
	"err_key_not_stored":      "%s anahtarının tam metni saklı değil (3.0 öncesi oluşturulmuş); `keys reset` ile yenileyin",
	"err_key_not_argv":        "anahtar komut satırından verilmez; istemde yazın ya da stdin'den okutun",
	"err_key_empty":           "anahtar boş",
	"err_route_not_found":     "böyle bir yönlendirme yok: %s",
	"err_file_exists":         "dosya zaten var: %s (üzerine yazmak için --yes)",
	"err_password_mismatch":   "yeni parolalar eşleşmiyor",
	"err_data_not_json":       "--data geçerli JSON olmalı",
	"prompt_admin_password":   "Yönetim parolası",
	"prompt_provider_key":     "%s sağlayıcı anahtarı",
	"prompt_current_password": "Mevcut parola",
	"prompt_new_password":     "Yeni parola (en az 6 karakter)",
	"prompt_repeat_password":  "Yeni parolayı yineleyin",
	"warning":                 "Uyarı",
	"estimated":               "tahmini",
	"no_data":                 "(veri yok)",
	"tui_unavailable":         "Tam ekran arayüz (tui) henüz hazır değil. Şimdilik diğer komutları kullanın: llm-router help",
	"tui_unavailable_short":   "tui henüz kullanılamıyor",

	// sütunlar ve etiketler
	"col_id": "KİMLİK", "col_name": "AD", "col_state": "DURUM", "col_enabled": "AÇIK", "col_key": "ANAHTAR",
	"col_models": "MODEL", "col_model": "MODEL", "col_provider": "SAĞLAYICI", "col_quality": "KALİTE",
	"col_context": "BAĞLAM", "col_mode": "MOD", "col_time": "ZAMAN", "col_task": "GÖREV", "col_status": "DURUM",
	"col_tokens": "TOKEN", "col_cost": "MALİYET", "col_duration": "SÜRE", "col_failures": "HATA",
	"col_paused_for": "DURAKLATMA", "col_last_error": "SON HATA", "col_req_day": "İSTEK/GÜN",
	"col_req_month": "İSTEK/AY", "col_tok_month": "TOKEN/AY", "col_last_used": "SON KULLANIM",
	"lbl_edition": "Paket", "help_edition": "paket: %s",
	"lbl_uptime": "Çalışma süresi", "lbl_api": "API", "lbl_admin": "Yönetim", "lbl_sharing": "Paylaşım",
	"lbl_keys": "Anahtarlar", "lbl_today": "Bugün", "lbl_month": "Bu ay",
	"lbl_id": "Kimlik", "lbl_time": "Zaman", "lbl_key": "Anahtar", "lbl_source": "Kaynak", "lbl_task": "Görev",
	"lbl_rule": "Kural", "lbl_model": "Model", "lbl_status": "Durum", "lbl_tokens": "Token", "lbl_cost": "Maliyet",
	"lbl_duration": "Süre", "lbl_flags": "Bayraklar", "lbl_error": "Hata",
	"lbl_language": "Dil", "lbl_default_tier": "Varsayılan kalite", "lbl_ui_mode": "Arayüz kipi", "lbl_theme": "Tema",
	"attempts":       "Denemeler",
	"state_active":   "etkin",
	"state_paused":   "duraklatılmış",
	"state_on":       "açık",
	"state_off":      "kapalı",
	"state_auto_off": "otomatik kapalı",
	"key_missing":    "anahtar yok",
	"key_src_stored": "kayıtlı",

	// status / usage
	"n_requests":       "%s istek",
	"n_tokens":         "%s token",
	"n_errors":         "%s hata",
	"avg_duration":     "ort. %s",
	"keys_summary":     "%d etkin, %d duraklatılmış",
	"sharing_off":      "kapalı",
	"sharing_open":     "açık",
	"sharing_closed":   "kapalı kapı",
	"health_ok":        "Sağlık sorunu yok.",
	"health_problems":  "Sağlık sorunları",
	"metric_requests":  "istek",
	"metric_tokens":    "token",
	"metric_errors":    "hata",
	"usage_daily":      "Günlük %s (son %d gün)",
	"usage_total_peak": "toplam %s · en yüksek %s",
	"usage_monthly":    "Aylık %s (son %d ay)",
	"top_models":       "En çok kullanılan modeller (bu ay)",
	"top_providers":    "En çok kullanılan sağlayıcılar (bu ay)",
	"top_keys":         "En çok kullanan anahtarlar (bu ay)",

	// kota
	"usage_quota":              "kullanım: llm-router quota [--refresh] [--json]",
	"usage_quota_interval":     "kullanım: llm-router quota interval <dakika|0>   (0 = kapalı, yoksa 5-1440)",
	"quota_unsupported_server": "Sunucu bu sürümde kota bildirmiyor (yönlendiriciyi güncelleyin).",
	"quota_auto_every":         "Otomatik denetim: %d dakikada bir",
	"quota_auto_off":           "Otomatik denetim: kapalı",
	"quota_last_run":           "son denetim %s",
	"quota_none":               "Etkin sağlayıcı yok.",
	"quota_measured":           "bugün: %s istek, %s token",
	"quota_info":               "bilgi",
	"col_free_models":          "ÜCRETSİZ MODEL", "col_checked": "DENETİM", "col_window": "PENCERE", "col_class": "SINIF",
	"col_left": "KALAN", "col_used": "KULLANIM", "col_resets": "YENİLENME",
	"quota_state_ok": "uygun", "quota_state_low": "az", "quota_state_empty": "bitti", "quota_state_unknown": "bilinmiyor",
	"quota_status_login": "giriş gerekli", "quota_status_error": "sorgu hatası", "quota_status_unsupported": "desteklenmiyor", "quota_status_pending": "sorgulanacak",
	"quota_paid_empty": "ücretli bitti", "quota_moved": "Kotası biten modeller sona alındı.",
	"quota_scope_all": "tümü", "quota_scope_free": "ücretsiz", "quota_scope_subscription": "abonelik", "quota_scope_credit": "kredi",
	"quota_win_balance": "bakiye", "quota_win_five_hour": "5 saat", "quota_win_week": "hafta", "quota_win_month": "ay",
	"quota_win_day": "gün", "quota_win_free_day": "ücretsiz / gün",
	"quota_unit_requests": "istek", "quota_unit_tokens": "tok", "quota_unit_credits": "kredi",

	// anahtarlar
	"keys_none":            "Hiç API anahtarı yok.",
	"usage_keys_add":       "kullanım: llm-router keys add <ad>",
	"usage_keys_ref":       "kullanım: llm-router keys %s <ad|kimlik>",
	"key_created":          "Anahtar oluşturuldu: %s",
	"key_created_note":     "Tam metni sonradan `llm-router keys show <ad>` ile de görebilirsiniz.",
	"key_paused":           "Anahtar duraklatıldı: %s",
	"key_resumed":          "Anahtar sürdürüldü: %s",
	"key_deleted":          "Anahtar silindi: %s",
	"key_reset":            "Anahtar yenilendi: %s (eskisi geçersiz)",
	"confirm_key_delete":   "%q anahtarı silinsin mi? Geri alınamaz.",
	"confirm_key_reset":    "%q anahtarı yenilensin mi? Eski anahtar çalışmaz olur.",
	"confirm_master_reset": "Master anahtar yenilensin mi? Eski anahtar çalışmaz olur.",
	"master_reset":         "Master anahtar yenilendi (eskisi geçersiz):",

	// sağlayıcılar, modeller, yönlendirme
	"usage_providers_id":          "kullanım: llm-router providers %s <sağlayıcı-kimliği>",
	"usage_models_id":             "kullanım: llm-router models %s <model-kimliği>",
	"usage_routes_show":           "kullanım: llm-router routes show <ad>",
	"provider_test_ok":            "%s: bağlantı tamam · %d ms",
	"provider_test_fail":          "%s: bağlantı sınaması başarısız",
	"provider_models_added":       "%d model eklendi",
	"provider_enabled":            "Sağlayıcı açıldı: %s",
	"provider_disabled":           "Sağlayıcı kapatıldı: %s",
	"provider_key_saved":          "%s anahtarı kaydedildi (%s)",
	"provider_key_deleted":        "%s anahtarı silindi",
	"provider_discovered":         "%s: %d model bulundu, %d eklendi, %d atlandı",
	"confirm_provider_key_delete": "%s sağlayıcısının anahtarı silinsin mi?",
	"model_enabled":               "Model açıldı: %s",
	"model_disabled":              "Model kapatıldı: %s",
	"models_hidden":               "%d kapalı model gizlendi (--all ile hepsini görün)",
	"models_gizli":                "%d gizli model var (--hidden ile görün, `models unhide` ile geri getirin)",
	"usage_providers_billing":     "kullanım: llm-router providers billing <sağlayıcı-kimliği> auto|free|subscription|credit",
	"usage_providers_autoadd":     "kullanım: llm-router providers auto-add <sağlayıcı-kimliği> on|off",
	"provider_autoadd_set":        "%s yeni modelleri otomatik ekleme: %s",
	"no_auto_add":                 "yeni model eklenmez",
	"usage_routes_freeonly":       "kullanım: llm-router routes free-only <ad> on|off",
	"route_free_only":             "Yalnız ücretsiz: %s",
	"route_free_only_set":         "%s yalnız ücretsiz: %s",
	"free_only":                   "yalnız ücretsiz",
	"usage_providers_header":      "kullanım: llm-router providers session-header <sağlayıcı-kimliği> <Başlık-Adı|none>",
	"usage_routes_mode":           "kullanım: llm-router routes mode <ad> fallback|round_robin|random|balanced",
	"usage_routes_ref":            "kullanım: llm-router routes %s <ad|none|--clear>",
	"usage_status_unpark":         "kullanım: llm-router status unpark <model-kimliği|all>",
	"provider_billing_set":        "%s ücret türü: %s",
	"provider_header_set":         "%s oturum başlığı: %s",
	"provider_header_cleared":     "%s oturum başlığı kaldırıldı",
	"plan_free":                   "Ücretsiz",
	"plan_credit":                 "Kredili",
	"col_session_header":          "OTURUM BAŞLIĞI",
	"col_reason":                  "NEDEN",
	"col_until":                   "DÖNÜŞ",
	"route_mode_set":              "%s modu: %s",
	"usage_status_parked":         "kullanım: llm-router status parked",
	"err_route_ambiguous":         "\"%s\" birden çok yönlendirmeye uyuyor: %s",
	"err_route_none_ambiguous":    "\"none\" adlı bir yönlendirme var: temizlemek için llm-router routes %s --clear kullanın ya da yönlendirmeyi yeniden adlandırın",
	"route_explicit_is":           "Açık model yedeği: %s",
	"route_background_is":         "Arka plan yönlendirmesi: %s",
	"park_quota":                  "Kota doldu",
	"park_balance":                "Kredi bitti",
	"park_rate":                   "Hız sınırı",
	"parked_none":                 "Beklemede model yok.",
	"unparked":                    "Bekletme kaldırıldı: %s",
	"unparked_all":                "Bütün bekletmeler kaldırıldı.",
	"not_parked":                  "%s beklemede değil.",
	"err_model_unknown":           "böyle bir model yok: %s",
	"confirm_unpark_all":          "Bütün modellerin bekletmesi kaldırılsın mı?",
	"usage_providers_sub":         "kullanım: llm-router providers subscription <sağlayıcı-kimliği> on|off",
	"usage_models_add":            "kullanım: llm-router models add <sağlayıcı-kimliği> <model-kimliği> [--name AD]",
	"provider_subscription_on":    "%s: ücretli abonelik olarak işaretlendi",
	"provider_subscription_off":   "%s: ücretli abonelik işareti kaldırıldı",
	"model_added":                 "Model eklendi: %s",
	"err_model_hidden":            "%s modeli gizli: önce `models unhide %s` ile geri getirin.",
	"model_hide_done":             "Model gizlendi: %s (%d yönlendirmeden ve kural zincirlerinden çıkarıldı; geri getirince kural zincirleri eskiye dönmez)",
	"model_unhide_done":           "Model geri getirildi: %s (%d yönlendirmeye eklendi)",
	"model_remove_done":           "Model kalıcı silindi: %s (%d yönlendirmeden ve kural zincirlerinden çıkarıldı)",
	"confirm_model_remove":        "%s modeli kalıcı silinsin mi? Keşif de geri eklemez; geri getirmek için `models add` kullanılır.",
	"state_hidden":                "gizli",
	"state_free_mark":             "$0",
	"model_free_done":             "Model ücretsiz sayılacak: %s (yerel modellerde etkisi yoktur)",
	"model_unfree_done":           "Ücretsiz işareti kaldırıldı: %s",
	"usage_models_context":        "kullanım: llm-router models context <model-kimliği> <token sayısı | 0 = bilinmiyor>",
	"model_context_done":          "Bağlam değiştirildi: %s = %d (0 = bilinmiyor)",
	"context_unknown":             "bilinmiyor",
	"col_plan":                    "PLAN",
	"plan_subscription":           "ücretli abonelik",
	"route_mode":                  "Mod: %s",
	"route_prompt":                "İstem: %s",
	"route_empty":                 "(model yok)",
	"default_tier_is":             "Varsayılan kalite: %s",
	"routes_none":                 "Özel yönlendirme yok.",

	// istekler, ayarlar, paylaşım, yedek, oturum
	"usage_requests_show":       "kullanım: llm-router requests show <kimlik>",
	"requests_none":             "Kayıtlı istek yok.",
	"usage_settings_set":        "kullanım: llm-router settings set language tr|en | default-tier <kalite> | ui-mode basic|advanced",
	"setting_saved":             "Ayar kaydedildi: %s = %s",
	"sharing_is_off":            "Paylaşım kapalı.",
	"sharing_is":                "Paylaşım: %s (%s), etkin anahtar: %d",
	"sharing_now_off":           "Paylaşım kapatıldı.",
	"usage_backup":              "kullanım: llm-router backup export [dosya] | backup import <dosya> [--replace]",
	"backup_imported":           "İçe aktarıldı: %d sağlayıcı anahtarı, %d kişi (%d kişi zaten vardı)",
	"err_backup_invalid":        "%s geçerli bir yedek dosyası değil",
	"confirm_backup_replace":    "Mevcut yapılandırma dosyadakiyle tamamen DEĞİŞTİRİLECEK; dosyada olmayan sağlayıcılar ve anahtarları silinir. Devam edilsin mi?",
	"backup_warning":            "DİKKAT: yedek dosyası sağlayıcı ve API anahtarlarını DÜZ METİN içerir; güvenli saklayın.",
	"backup_written":            "Yedek yazıldı: %s (%d bayt)",
	"password_changed":          "Yönetim parolası değiştirildi.",
	"password_set":              "Yönetim parolası belirlendi.",
	"logged_in":                 "Giriş yapıldı: %s (yol: %s)",
	"not_logged_in":             "Kayıtlı oturum yok.",
	"logged_out":                "Oturum kapatıldı.",
	"logout_server_unreachable": "Sunucuya ulaşılamadı; yalnız yerel oturum silindi.",
	"usage_api":                 "kullanım: llm-router api <YÖNTEM> <yol> [--data JSON|@dosya]",

	// yardım
	"help_main": `Tekno LLM Router komut satırı

Kullanım: llm-router [genel bayraklar] <komut> [bağımsız değişkenler]
Komut verilmezse sunucu başlar.

Komutlar:
  status                 sürüm, çalışma süresi, adresler, bugün/bu ay, sağlık sorunları (parked unpark)
  usage                  günlük/aylık çubuk grafik, en çok kullanılanlar
  quota                  sağlayıcı kotaları ve ücretsiz modeller (--refresh; interval)
  keys                   API anahtarları (list add pause resume delete show reset master)
  providers              sağlayıcılar (list test enable disable set-key delete-key discover auto-add subscription billing session-header)
  models                 modeller (list add enable disable hide unhide remove free unfree context)
  routes                 özel yönlendirmeler (list show mode free-only fallback background)
  requests               son istekler; requests show <kimlik>
  settings               ayarlar (get set)
  sharing                paylaşım durumu; sharing off
  backup export [dosya]  tam yedek (anahtarlar düz metin!)
  backup import <dosya>  yedeği yükle (--replace: tamamen değiştir)
  password               yönetim parolasını belirle / değiştir
  login | logout         oturum aç / kapat
  api <YÖNTEM> <yol>     ham yönetim API çağrısı
  tui                    tam ekran arayüz (7 sekme; tarayıcıdaki panoyla aynı sunucu)
  help [komut]           yardım

Genel bayraklar (komuttan önce ya da sonra):
  -config DOSYA    yapılandırma dosyası (sunucuyla aynı varsayılan)
  -data KLASÖR     veri klasörü (--data-dir de olur; api komutundan sonra --data istek gövdesidir)
  --url ADRES      yönetim adresi (örn. http://127.0.0.1:8788)
  --json           makine okur JSON çıktısı
  --lang tr|en     çıktı dili (varsayılan: sunucunun dili)
  --yes, -y        onay sormadan yıkıcı işlemleri yap

Çıkış kodları: 0 tamam, 1 hata, 2 kullanım, 3 sunucuya ulaşılamadı, 4 giriş başarısız`,
	"help_status":    "llm-router status\n  Sürüm, çalışma süresi, adresler, paylaşım, bugün ve bu ay toplamları, sağlık sorunları.\nllm-router status parked   (bekletilen modeller: neden ve dönüş saati)\nllm-router status unpark <model-kimliği|all>   (bekletmeyi kaldırır; all onay ister)",
	"help_usage":     "llm-router usage [--days N] [--metric requests|tokens|errors]\n  Günlük (en çok 30 gün) ve aylık çubuk grafik; bu ayın en çok kullanılan modelleri, sağlayıcıları, anahtarları.",
	"help_quota":     "llm-router quota [--refresh] [--json]\n  Sağlayıcı başına kota durumu, pencereler (kalan, kullanılan, yenilenme), ücretsiz model sayısı ve son denetim.\n  --refresh önce bütün sağlayıcıları yeniden sorgular.\nllm-router quota interval <dakika|0>   (otomatik denetim aralığı: 0 = kapalı, yoksa 5-1440)",
	"help_keys":      "llm-router keys [list]\nllm-router keys add <ad>\nllm-router keys pause|resume <ad|kimlik>\nllm-router keys delete|reset <ad|kimlik>   (onay ister)\nllm-router keys show <ad|kimlik>\nllm-router keys master [--reset]",
	"help_providers": "llm-router providers [list]\nllm-router providers test|enable|disable|discover <kimlik>\nllm-router providers set-key <kimlik>   (anahtar istemden ya da stdin'den okunur, komut satırından asla)\nllm-router providers delete-key <kimlik>   (onay ister)\nllm-router providers subscription <kimlik> on|off   (\"Ücretli abonelik\" işareti)\nllm-router providers billing <kimlik> auto|free|subscription|credit   (ücret türü)\nllm-router providers session-header <kimlik> <Başlık-Adı|none>   (konuşma kimliği başlığı)\nllm-router providers auto-add <kimlik> on|off   (denetim ve sınama yeni model eklesin mi)",
	"help_models":    "llm-router models [list] [--provider KİMLİK] [--all] [--hidden]\nllm-router models context <model-kimliği> <token|0>\nllm-router models enable|disable <model-kimliği>\nllm-router models add <sağlayıcı-kimliği> <model-kimliği> [--name AD]   (listede çıkmayan modeli elle ekler)\nllm-router models hide|unhide <model-kimliği>   (gizle: kapatır, yönlendirmelerden çıkarır; geri getir: açar, yönlendirmelere koyar)\nllm-router models remove <model-kimliği>   (kalıcı siler, onay ister; geri getirmek için add)\nllm-router models free|unfree <model-kimliği>   (ücretsiz say: kredili/abonelikli sağlayıcıdaki ücretsiz modeli öne alır; $0 ile gösterilir)",
	"help_routes":    "llm-router routes [list]\nllm-router routes show <ad>\nllm-router routes mode <ad> fallback|round_robin|random|balanced\nllm-router routes free-only <ad> on|off   (yalnız ücretsiz ve yerel modeller; ücretli olabilecek atlanır)\nllm-router routes fallback <ad|none|--clear>   (açıkça istenen model cevap veremezse kullanılacak yönlendirme)\nllm-router routes background <ad|none|--clear>   (arka plan istekleri için yönlendirme)",
	"help_requests":  "llm-router requests [--limit N] [--errors]\nllm-router requests show <kimlik>",
	"help_settings":  "llm-router settings [get]\nllm-router settings set language tr|en | default-tier <kalite> | ui-mode basic|advanced",
	"help_sharing":   "llm-router sharing [status]\nllm-router sharing off",
	"help_backup":    "llm-router backup export [dosya|-]\n  Sağlayıcı ve API anahtarlarını düz metin içerir.\nllm-router backup import <dosya> [--replace] [--yes]\n  Varsayılan: eşleşen sağlayıcı, model, yönlendirme ve anahtarların üzerine yazar, yenileri ve yeni kişileri ekler.\n  Bütçe, kota kayıtları, özellik bayrakları ve genel ayarlar alınmaz.\n  --replace: her ayarı dosyadaki hâle getirir (yeni kurulum için).",
	"help_password":  "llm-router password\n  Yönetim parolasını belirler (ilk kurulum) ya da değiştirir (terminal gerekir).",
	"help_login":     "llm-router login\n  Yeni oturum açar (jeton dosyası, LLM_ROUTER_ADMIN_PASSWORD ya da parola istemi).",
	"help_logout":    "llm-router logout\n  Sunucudaki ve yerel önbellekteki oturumu kapatır.",
	"help_api":       "llm-router api <GET|POST|PUT|DELETE> <yol> [--data JSON|@dosya|@-]\n  Yol `/admin/api/...` ya da kısa biçim (örn. overview).",
	"help_tui":       "llm-router tui\n  Tam ekran metin arayüzü (terminal gerekir): pano, anahtarlar, sağlayıcılar, yönlendirme, istekler, ayarlar, kota.\n  Sekmeler 1-7 / Tab, yardım ?, çıkış q.",
	"help_help":      "llm-router help [komut]",
	"help_version":   "llm-router version",
}

var dictEN = map[string]string{
	// errors and general
	"err_usage":               "Usage error",
	"err_try_help":            "For help: llm-router help",
	"err_error":               "Error",
	"err_login":               "Login failed",
	"err_unreachable":         "Router is not running at %s; start it with `llm-router`.",
	"err_retry_after":         "Retry in %d seconds.",
	"err_unknown_command":     "unknown command: %s",
	"err_unknown_sub":         "unknown subcommand for %s: %s",
	"err_confirm_needed":      "confirmation required: no terminal, pass --yes",
	"err_cancelled":           "cancelled",
	"err_no_terminal":         "this action needs an interactive terminal",
	"err_key_not_found":       "no such key: %s",
	"err_key_ambiguous":       "name matches more than one key: %s (use the id)",
	"err_key_not_stored":      "the full text of key %s is not stored (created before 3.0); renew it with `keys reset`",
	"err_key_not_argv":        "the key is never taken from the command line; type it at the prompt or pipe it on stdin",
	"err_key_empty":           "key is empty",
	"err_route_not_found":     "no such route: %s",
	"err_file_exists":         "file already exists: %s (use --yes to overwrite)",
	"err_password_mismatch":   "new passwords do not match",
	"err_data_not_json":       "--data must be valid JSON",
	"prompt_admin_password":   "Admin password",
	"prompt_provider_key":     "API key for provider %s",
	"prompt_current_password": "Current password",
	"prompt_new_password":     "New password (at least 6 characters)",
	"prompt_repeat_password":  "Repeat the new password",
	"warning":                 "Warning",
	"estimated":               "estimated",
	"no_data":                 "(no data)",
	"tui_unavailable":         "The full-screen interface (tui) is not available yet. Use the other commands for now: llm-router help",
	"tui_unavailable_short":   "tui is not available yet",

	// columns and labels
	"col_id": "ID", "col_name": "NAME", "col_state": "STATE", "col_enabled": "ENABLED", "col_key": "KEY",
	"col_models": "MODELS", "col_model": "MODEL", "col_provider": "PROVIDER", "col_quality": "QUALITY",
	"col_context": "CONTEXT", "col_mode": "MODE", "col_time": "TIME", "col_task": "TASK", "col_status": "STATUS",
	"col_tokens": "TOKENS", "col_cost": "COST", "col_duration": "DURATION", "col_failures": "FAILURES",
	"col_paused_for": "PAUSED FOR", "col_last_error": "LAST ERROR", "col_req_day": "REQ/DAY",
	"col_req_month": "REQ/MONTH", "col_tok_month": "TOK/MONTH", "col_last_used": "LAST USED",
	"lbl_edition": "Edition", "help_edition": "edition: %s",
	"lbl_uptime": "Uptime", "lbl_api": "API", "lbl_admin": "Admin", "lbl_sharing": "Sharing",
	"lbl_keys": "Keys", "lbl_today": "Today", "lbl_month": "Month",
	"lbl_id": "ID", "lbl_time": "Time", "lbl_key": "Key", "lbl_source": "Source", "lbl_task": "Task",
	"lbl_rule": "Rule", "lbl_model": "Model", "lbl_status": "Status", "lbl_tokens": "Tokens", "lbl_cost": "Cost",
	"lbl_duration": "Duration", "lbl_flags": "Flags", "lbl_error": "Error",
	"lbl_language": "Language", "lbl_default_tier": "Default quality", "lbl_ui_mode": "UI mode", "lbl_theme": "Theme",
	"attempts":       "Attempts",
	"state_active":   "active",
	"state_paused":   "paused",
	"state_on":       "on",
	"state_off":      "off",
	"state_auto_off": "auto-off",
	"key_missing":    "no key",
	"key_src_stored": "stored",

	// status / usage
	"n_requests":       "%s requests",
	"n_tokens":         "%s tokens",
	"n_errors":         "%s errors",
	"avg_duration":     "avg %s",
	"keys_summary":     "%d active, %d paused",
	"sharing_off":      "off",
	"sharing_open":     "open",
	"sharing_closed":   "gate closed",
	"health_ok":        "No health problems.",
	"health_problems":  "Health problems",
	"metric_requests":  "requests",
	"metric_tokens":    "tokens",
	"metric_errors":    "errors",
	"usage_daily":      "Daily %s (last %d days)",
	"usage_total_peak": "total %s · peak %s",
	"usage_monthly":    "Monthly %s (last %d months)",
	"top_models":       "Top models (this month)",
	"top_providers":    "Top providers (this month)",
	"top_keys":         "Top keys (this month)",

	// keys
	"keys_none":            "No API keys yet.",
	"usage_keys_add":       "usage: llm-router keys add <name>",
	"usage_keys_ref":       "usage: llm-router keys %s <name|id>",
	"key_created":          "Key created: %s",
	"key_created_note":     "You can show the full text again later with `llm-router keys show <name>`.",
	"key_paused":           "Key paused: %s",
	"key_resumed":          "Key resumed: %s",
	"key_deleted":          "Key deleted: %s",
	"key_reset":            "Key renewed: %s (the old one no longer works)",
	"confirm_key_delete":   "Delete key %q? This cannot be undone.",
	"confirm_key_reset":    "Reset key %q? The old key will stop working.",
	"confirm_master_reset": "Reset the master key? The old key will stop working.",
	"master_reset":         "Master key renewed (the old one no longer works):",

	// providers, models, routing
	"usage_providers_id":          "usage: llm-router providers %s <provider-id>",
	"usage_models_id":             "usage: llm-router models %s <model-id>",
	"usage_routes_show":           "usage: llm-router routes show <name>",
	"provider_test_ok":            "%s: connection ok · %d ms",
	"provider_test_fail":          "%s: connection test failed",
	"provider_models_added":       "%d models added",
	"provider_enabled":            "Provider enabled: %s",
	"provider_disabled":           "Provider disabled: %s",
	"provider_key_saved":          "Key for %s saved (%s)",
	"provider_key_deleted":        "Key for %s deleted",
	"provider_discovered":         "%s: %d models found, %d added, %d skipped",
	"confirm_provider_key_delete": "Delete the key of provider %s?",
	"model_enabled":               "Model enabled: %s",
	"model_disabled":              "Model disabled: %s",
	"models_hidden":               "%d disabled models hidden (use --all to see everything)",
	"models_gizli":                "%d hidden models (use --hidden to list them, `models unhide` to restore)",
	"usage_providers_billing":     "usage: llm-router providers billing <provider-id> auto|free|subscription|credit",
	"usage_providers_autoadd":     "usage: llm-router providers auto-add <provider-id> on|off",
	"provider_autoadd_set":        "%s add new models automatically: %s",
	"no_auto_add":                 "no new models",
	"usage_routes_freeonly":       "usage: llm-router routes free-only <name> on|off",
	"route_free_only":             "Free only: %s",
	"route_free_only_set":         "%s free only: %s",
	"free_only":                   "free only",
	"usage_providers_header":      "usage: llm-router providers session-header <provider-id> <Header-Name|none>",
	"usage_routes_mode":           "usage: llm-router routes mode <name> fallback|round_robin|random|balanced",
	"usage_routes_ref":            "usage: llm-router routes %s <name|none|--clear>",
	"usage_status_unpark":         "usage: llm-router status unpark <model-id|all>",
	"provider_billing_set":        "%s billing: %s",
	"provider_header_set":         "%s session header: %s",
	"provider_header_cleared":     "%s session header removed",
	"plan_free":                   "Free",
	"plan_credit":                 "Credit",
	"col_session_header":          "SESSION HEADER",
	"col_reason":                  "REASON",
	"col_until":                   "BACK AT",
	"route_mode_set":              "%s mode: %s",
	"usage_status_parked":         "usage: llm-router status parked",
	"err_route_ambiguous":         "\"%s\" matches more than one route: %s",
	"err_route_none_ambiguous":    "a route named \"none\" exists: use llm-router routes %s --clear to clear, or rename the route",
	"route_explicit_is":           "Explicit-model fallback route: %s",
	"route_background_is":         "Background route: %s",
	"park_quota":                  "Quota used up",
	"park_balance":                "Out of credit",
	"park_rate":                   "Rate limit",
	"parked_none":                 "No parked models.",
	"unparked":                    "Park cleared: %s",
	"unparked_all":                "All parks cleared.",
	"not_parked":                  "%s is not parked.",
	"err_model_unknown":           "no such model: %s",
	"confirm_unpark_all":          "Clear the park of every model?",
	"usage_providers_sub":         "usage: llm-router providers subscription <provider-id> on|off",
	"usage_models_add":            "usage: llm-router models add <provider-id> <model-id> [--name NAME]",
	"provider_subscription_on":    "%s: marked as a paid subscription",
	"provider_subscription_off":   "%s: paid-subscription mark removed",
	"model_added":                 "Model added: %s",
	"err_model_hidden":            "Model %s is hidden: restore it first with `models unhide %s`.",
	"model_hide_done":             "Model hidden: %s (removed from %d routes and rule chains; restoring does not bring rule chains back)",
	"model_unhide_done":           "Model restored: %s (added back to %d routes)",
	"model_remove_done":           "Model permanently deleted: %s (removed from %d routes and rule chains)",
	"confirm_model_remove":        "Permanently delete model %s? Discovery will not add it back; use `models add` to restore it.",
	"state_hidden":                "hidden",
	"state_free_mark":             "$0",
	"model_free_done":             "Model is now counted as free: %s (no effect on local models)",
	"model_unfree_done":           "Free mark removed: %s",
	"usage_models_context":        "usage: llm-router models context <model-id> <tokens | 0 = unknown>",
	"model_context_done":          "Context window changed: %s = %d (0 = unknown)",
	"context_unknown":             "unknown",
	"col_plan":                    "PLAN",
	"plan_subscription":           "paid subscription",
	"route_mode":                  "Mode: %s",
	"route_prompt":                "Prompt: %s",
	"route_empty":                 "(no models)",
	"default_tier_is":             "Default quality: %s",
	"routes_none":                 "No custom routes.",

	// requests, settings, sharing, backup, session
	"usage_requests_show":       "usage: llm-router requests show <id>",
	"requests_none":             "No requests recorded.",
	"usage_settings_set":        "usage: llm-router settings set language tr|en | default-tier <quality> | ui-mode basic|advanced",
	"setting_saved":             "Setting saved: %s = %s",
	"sharing_is_off":            "Sharing is off.",
	"sharing_is":                "Sharing: %s (%s), active keys: %d",
	"sharing_now_off":           "Sharing switched off.",
	"usage_backup":              "usage: llm-router backup export [file] | backup import <file> [--replace]",
	"backup_imported":           "Imported: %d provider key(s), %d person(s) (%d already present)",
	"err_backup_invalid":        "%s is not a valid backup file",
	"confirm_backup_replace":    "The current configuration will be REPLACED by the file; providers not in the file and their keys are deleted. Continue?",
	"backup_warning":            "WARNING: the backup file holds provider and API keys in PLAIN TEXT; store it safely.",
	"backup_written":            "Backup written: %s (%d bytes)",
	"password_changed":          "Admin password changed.",
	"password_set":              "Admin password set.",
	"logged_in":                 "Logged in: %s (method: %s)",
	"not_logged_in":             "No saved session.",
	"logged_out":                "Logged out.",
	"logout_server_unreachable": "Server not reachable; only the local session was removed.",
	"usage_api":                 "usage: llm-router api <METHOD> <path> [--data JSON|@file]",

	// quota
	"usage_quota":              "usage: llm-router quota [--refresh] [--json]",
	"usage_quota_interval":     "usage: llm-router quota interval <minutes|0>   (0 = off, otherwise 5-1440)",
	"quota_unsupported_server": "This server version does not report quotas (update the router).",
	"quota_auto_every":         "Automatic check: every %d min",
	"quota_auto_off":           "Automatic check: off",
	"quota_last_run":           "last run %s",
	"quota_none":               "No enabled providers.",
	"quota_measured":           "today: %s requests, %s tokens",
	"quota_info":               "info",
	"col_free_models":          "FREE MODELS", "col_checked": "CHECKED", "col_window": "WINDOW", "col_class": "CLASS",
	"col_left": "REMAINING", "col_used": "USED", "col_resets": "RESETS",
	"quota_state_ok": "ok", "quota_state_low": "low", "quota_state_empty": "empty", "quota_state_unknown": "unknown",
	"quota_status_login": "login needed", "quota_status_error": "query failed", "quota_status_unsupported": "unsupported", "quota_status_pending": "pending",
	"quota_paid_empty": "paid empty", "quota_moved": "Models out of quota are moved to the end.",
	"quota_scope_all": "all", "quota_scope_free": "free", "quota_scope_subscription": "subscription", "quota_scope_credit": "credit",
	"quota_win_balance": "balance", "quota_win_five_hour": "5 hours", "quota_win_week": "week", "quota_win_month": "month",
	"quota_win_day": "day", "quota_win_free_day": "free / day",
	"quota_unit_requests": "req", "quota_unit_tokens": "tok", "quota_unit_credits": "cr",

	// help
	"help_main": `Tekno LLM Router command line

Usage: llm-router [global flags] <command> [arguments]
With no command the server starts.

Commands:
  status                 version, uptime, addresses, today/month totals, health problems (parked unpark)
  usage                  daily/monthly bar charts, top models/providers/keys
  quota                  provider quotas and free models (--refresh; interval)
  keys                   API keys (list add pause resume delete show reset master)
  providers              providers (list test enable disable set-key delete-key discover auto-add subscription billing session-header)
  models                 models (list add enable disable hide unhide remove free unfree context)
  routes                 custom routes (list show mode free-only fallback background)
  requests               recent requests; requests show <id>
  settings               settings (get set)
  sharing                sharing status; sharing off
  backup export [file]   full backup (keys in plain text!)
  backup import <file>   load a backup (--replace: replace everything)
  password               set / change the admin password
  login | logout         open / close a session
  api <METHOD> <path>    raw admin API call
  tui                    full-screen interface (7 tabs; same server as the browser)
  help [command]         help

Global flags (before or after the command):
  -config FILE     config file (same default as the server)
  -data DIR        data directory (also --data-dir; after the api command --data is the request body)
  --url ADDRESS    admin address (e.g. http://127.0.0.1:8788)
  --json           machine-readable JSON output
  --lang tr|en     output language (default: the server's language)
  --yes, -y        do destructive actions without asking

Exit codes: 0 ok, 1 error, 2 usage, 3 server not reachable, 4 login failed`,
	"help_status":    "llm-router status\n  Version, uptime, addresses, sharing, today and month totals, health problems.\nllm-router status parked   (parked models: reason and return time)\nllm-router status unpark <model-id|all>   (clears the park; all asks for confirmation)",
	"help_usage":     "llm-router usage [--days N] [--metric requests|tokens|errors]\n  Daily (up to 30 days) and monthly bar charts; this month's top models, providers and keys.",
	"help_quota":     "llm-router quota [--refresh] [--json]\n  Quota state per provider, windows (remaining, used, reset), free model count and last check.\n  --refresh queries every provider first.\nllm-router quota interval <minutes|0>   (automatic check interval: 0 = off, otherwise 5-1440)",
	"help_keys":      "llm-router keys [list]\nllm-router keys add <name>\nllm-router keys pause|resume <name|id>\nllm-router keys delete|reset <name|id>   (asks for confirmation)\nllm-router keys show <name|id>\nllm-router keys master [--reset]",
	"help_providers": "llm-router providers [list]\nllm-router providers test|enable|disable|discover <id>\nllm-router providers set-key <id>   (key is read from a prompt or stdin, never from the command line)\nllm-router providers delete-key <id>   (asks for confirmation)\nllm-router providers subscription <id> on|off   (\"Paid subscription\" mark)\nllm-router providers billing <id> auto|free|subscription|credit   (how it is paid)\nllm-router providers session-header <id> <Header-Name|none>   (conversation id header)\nllm-router providers auto-add <id> on|off   (may the model check and test add new models)",
	"help_models":    "llm-router models [list] [--provider ID] [--all] [--hidden]\nllm-router models context <model-id> <tokens|0>\nllm-router models enable|disable <model-id>\nllm-router models add <provider-id> <model-id> [--name NAME]   (adds a model the provider list does not show)\nllm-router models hide|unhide <model-id>   (hide: turns it off and removes it from routes; unhide: turns it on and puts it back)\nllm-router models remove <model-id>   (permanent delete, asks first; use add to restore it)\nllm-router models free|unfree <model-id>   (count as free: tries a free model of a prepaid/subscription provider first; shown as $0)",
	"help_routes":    "llm-router routes [list]\nllm-router routes show <name>\nllm-router routes mode <name> fallback|round_robin|random|balanced\nllm-router routes free-only <name> on|off   (free and local models only; anything that may cost money is skipped)\nllm-router routes fallback <name|none|--clear>   (route used when an explicitly requested model cannot answer)\nllm-router routes background <name|none|--clear>   (route for background requests)",
	"help_requests":  "llm-router requests [--limit N] [--errors]\nllm-router requests show <id>",
	"help_settings":  "llm-router settings [get]\nllm-router settings set language tr|en | default-tier <quality> | ui-mode basic|advanced",
	"help_sharing":   "llm-router sharing [status]\nllm-router sharing off",
	"help_backup":    "llm-router backup export [file|-]\n  Contains provider and API keys in plain text.\nllm-router backup import <file> [--replace] [--yes]\n  Default: overwrites matching providers, models, routes and keys, adds new ones and new people.\n  Budget, quota records, feature flags and general settings are not imported.\n  --replace: make every setting match the file (use on a new install).",
	"help_password":  "llm-router password\n  Sets the admin password (first run) or changes it (needs a terminal).",
	"help_login":     "llm-router login\n  Opens a fresh session (token file, LLM_ROUTER_ADMIN_PASSWORD or a password prompt).",
	"help_logout":    "llm-router logout\n  Closes the session on the server and in the local cache.",
	"help_api":       "llm-router api <GET|POST|PUT|DELETE> <path> [--data JSON|@file|@-]\n  The path is `/admin/api/...` or a short form (e.g. overview).",
	"help_tui":       "llm-router tui\n  Full-screen text interface (needs a terminal): dashboard, keys, providers, routing, requests, settings, quota.\n  Tabs 1-7 / Tab, help ?, quit q.",
	"help_help":      "llm-router help [command]",
	"help_version":   "llm-router version",
}
