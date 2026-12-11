// Package edition, ikilinin hangi sürümünün (build etiketleriyle) derlendiğini söyler.
//
//	desktop-cli  etiket yok   sunucu + tarayıcı arayüzü + komut satırı/TUI (varsayılan)
//	desktop      -tags nocli  sunucu + tarayıcı arayüzü
//	cli          -tags noui   sunucu + komut satırı/TUI (tarayıcı arayüzü gömülü değil)
//
// Name, HasUI ve HasCLI etiketli dosyalarda tanımlanır; "nocli" ile "noui" birlikte
// verilirse derleme bilerek hata verir.
package edition

// Sürüm adları (paket adları ve /admin/api/me yanıtı bunları kullanır).
const (
	DesktopCLI = "desktop-cli"
	Desktop    = "desktop"
	CLI        = "cli"
)

// Label, bir sürüm adının insan okur etiketini verir (lang "tr" ya da "en").
// Tanınmayan ad olduğu gibi döner (daha yeni bir sunucunun sürümü olabilir).
func Label(name, lang string) string {
	tr := lang == "tr"
	switch name {
	case DesktopCLI:
		if tr {
			return "Masaüstü + CLI"
		}
		return "Desktop + CLI"
	case Desktop:
		if tr {
			return "Masaüstü"
		}
		return "Desktop"
	case CLI:
		return "CLI"
	}
	return name
}

// ThisLabel, bu ikilinin sürümünün etiketidir.
func ThisLabel(lang string) string { return Label(Name, lang) }
