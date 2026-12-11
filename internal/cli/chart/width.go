package chart

import (
	"strings"
	"unicode"
)

// runeWidth, bir karakterin terminalde kapladığı hücre sayısıdır: birleştirici
// işaretler 0, geniş (CJK/emoji) karakterler 2, diğerleri 1. Türkçe harfler ve
// kutu/blok karakterleri 1'dir.
func runeWidth(r rune) int {
	switch {
	case r == 0 || r == '​' || r == '‍' || r == '️':
		return 0
	case unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || unicode.Is(unicode.Cf, r):
		return 0
	case r < 0x20 || (r >= 0x7f && r < 0xa0):
		return 0
	case r >= 0x1100 && r <= 0x115f,
		r >= 0x2e80 && r <= 0xa4cf,
		r >= 0xac00 && r <= 0xd7a3,
		r >= 0xf900 && r <= 0xfaff,
		r >= 0xfe30 && r <= 0xfe6f,
		r >= 0xff00 && r <= 0xff60,
		r >= 0xffe0 && r <= 0xffe6,
		r >= 0x1f300 && r <= 0x1f64f,
		r >= 0x1f900 && r <= 0x1f9ff,
		r >= 0x20000 && r <= 0x3fffd:
		return 2
	}
	return 1
}

// Width, metnin ekran genişliğidir (ANSI kaçış dizileri sayılmaz).
func Width(s string) int {
	w := 0
	for _, r := range StripANSI(s) {
		w += runeWidth(r)
	}
	return w
}

// Align, hücre hizasıdır.
type Align int

const (
	Left Align = iota
	Right
)

// Pad, metni w genişliğine boşlukla tamamlar (a'ya göre). Zaten genişse dokunmaz.
func Pad(s string, w int, a Align) string {
	gap := w - Width(s)
	if gap <= 0 {
		return s
	}
	if a == Right {
		return strings.Repeat(" ", gap) + s
	}
	return s + strings.Repeat(" ", gap)
}

// Truncate, metni en çok w hücreye kısaltır; kesilirse sonuna "…" ekler. ANSI
// dizileri korunur (kesilmişse renk sıfırlanır). w <= 0 boş metin verir.
func Truncate(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if Width(s) <= w {
		return s
	}
	var b strings.Builder
	rs := []rune(s)
	used, sawEsc := 0, false
	limit := w - 1 // "…" için yer
	for i := 0; i < len(rs); i++ {
		if rs[i] == 0x1b && i+1 < len(rs) && rs[i+1] == '[' {
			j := i + 2
			for j < len(rs) && !(rs[j] >= 0x40 && rs[j] <= 0x7e) {
				j++
			}
			if j < len(rs) {
				b.WriteString(string(rs[i : j+1]))
				sawEsc = true
				i = j
				continue
			}
		}
		rw := runeWidth(rs[i])
		if used+rw > limit {
			break
		}
		b.WriteRune(rs[i])
		used += rw
	}
	if sawEsc {
		b.WriteString("\x1b[0m")
	}
	b.WriteString("…")
	return b.String()
}
