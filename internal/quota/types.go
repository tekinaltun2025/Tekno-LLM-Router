// Package quota, sağlayıcıların kalan kotasını ve ücretsiz model listesini tutar.
// Yönlendirici bu durumu yalnız okur; yapılandırmaya ve rotalara hiç yazılmaz,
// böylece kota yenilendiğinde model kendiliğinden geri gelir.
package quota

import "time"

// State, bir maliyet sınıfı için kotanın durumudur.
type State string

const (
	// Unknown: bilgi yok, bayat ya da sorgu başarısız. Yönlendirmeyi etkilemez.
	Unknown State = "unknown"
	OK      State = "ok"
	// Low: aynı sınıfta öteki adaylardan sonra denenir.
	Low State = "low"
	// Empty: aday elenmez, zincirin sonuna alınır.
	Empty State = "empty"
)

// Pencerenin hangi maliyet sınıfını ödediği (router.Class* değerleriyle aynı).
const (
	ScopeAll          = "all" // ücretsiz sınıf HARİÇ her şey
	ScopeFree         = "free"
	ScopeSubscription = "subscription"
	ScopeCredit       = "credit"
)

// Snapshot.Status değerleri.
const (
	StatusOK          = "ok"
	StatusLogin       = "login"       // anahtar/giriş eksik ya da yetkisiz
	StatusError       = "error"       // sorgu başarısız ya da yanıt tanınmadı
	StatusUnsupported = "unsupported" // sağlayıcı kalan kotayı bildirmiyor
)

// Window, tek bir kota penceresi ya da bakiyedir. Bilinmeyen sayılar nil kalır:
// "bilinmiyor" hiçbir zaman sıfır sayılmaz.
type Window struct {
	Key         string     `json:"key"`   // balance | five_hour | week | month | day | free_day
	Scope       string     `json:"scope"` // Scope*
	Used        *float64   `json:"used,omitempty"`
	Limit       *float64   `json:"limit,omitempty"`
	Remaining   *float64   `json:"remaining,omitempty"`
	UsedPercent *float64   `json:"used_percent,omitempty"` // 0-100
	Unit        string     `json:"unit,omitempty"`         // usd | cny | requests | tokens | credits | percent
	ResetsAt    *time.Time `json:"resets_at,omitempty"`
	// Info: yalnız gösterim; yönlendirmeyi etkilemez.
	Info bool `json:"info,omitempty"`
}

// Snapshot, bir sağlayıcının son sorgu sonucudur.
type Snapshot struct {
	ProviderID string    `json:"provider_id"`
	Status     string    `json:"status"`
	Note       string    `json:"note,omitempty"` // kullanıcıya gösterilecek hata/ipucu; asla anahtar içermez
	Windows    []Window  `json:"windows,omitempty"`
	FetchedAt  time.Time `json:"fetched_at"`
	// FreeModels: sağlayıcının kendi bildirdiği ücretsiz upstream model kimlikleri
	// (küçük harf). nil = liste yok; boş dilim = liste var ve ücretsiz model yok.
	FreeModels []string  `json:"free_models"`
	FreeAt     time.Time `json:"free_at"`
}

// View, yönlendiricinin gördüğü yüzdür. Uygulayan eşzamanlı kullanıma güvenli olmalıdır.
type View interface {
	// State, sağlayıcının class sınıfındaki modelleri için güncel durumu ve
	// (Empty/Low ise) kısa nedeni döndürür.
	State(providerID, class string) (State, string)
	// Free, sağlayıcının güncel ücretsiz listesine göre modelin ücretsiz olup
	// olmadığını döndürür. known=false ise liste yok ya da bayattır.
	Free(providerID, upstreamModel string) (free, known bool)
}
