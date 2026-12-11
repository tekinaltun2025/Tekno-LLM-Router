package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/tekinaltun/llm-router/internal/cli/chart"
)

// sty, arayüzün renk katmanıdır. Tek vurgu rengi (camgöbeği) ve durum renkleri
// (yeşil/sarı/kırmızı) terminalin 16 renkli paletinden gelir; böylece koyu ve açık
// temalarda okunur kalır. NO_COLOR varsa yalnız öznitelikler (kalın, soluk, ters
// renk) kullanılır: seçili satır renk olmadan da ters renkle ve "▸" imiyle görünür.
type sty struct{ color bool }

func (s sty) attr(code, t string) string {
	if t == "" {
		return t
	}
	return "\x1b[" + code + "m" + t + "\x1b[0m"
}

func (s sty) hue(code, t string) string {
	if !s.color {
		return t
	}
	return s.attr(code, t)
}

func (s sty) Bold(t string) string   { return s.attr("1", t) }
func (s sty) Dim(t string) string    { return s.attr("2", t) }
func (s sty) Rev(t string) string    { return s.attr("7", t) }
func (s sty) Accent(t string) string { return s.hue("36", t) }
func (s sty) Good(t string) string   { return s.hue("32", t) }
func (s sty) Warn(t string) string   { return s.hue("33", t) }
func (s sty) Bad(t string) string    { return s.hue("31", t) }

// AccentBold: vurgu rengi + kalın (etkin sekme, başlıklar).
func (s sty) AccentBold(t string) string {
	if t == "" {
		return t
	}
	if s.color {
		return "\x1b[1;36m" + t + "\x1b[0m"
	}
	return s.Bold(t)
}

// chart, chart paketinin renk katmanıdır (renk yoksa düz metin).
func (s sty) chart() chart.Style { return chart.Style{Enabled: s.color} }

// plain, ANSI dizilerini atar.
func plain(s string) string { return ansi.Strip(s) }

// dw, ekran genişliğidir (ANSI sayılmaz).
func dw(s string) int { return ansi.StringWidth(s) }

// fit, satırı en çok w hücreye kısaltır (güvenlik ağı: hiçbir satır taşmaz).
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if dw(s) <= w {
		return s
	}
	return ansi.Truncate(s, w, "…")
}

// pad, satırı tam w hücreye tamamlar/kısaltır.
func pad(s string, w int) string {
	s = fit(s, w)
	if g := w - dw(s); g > 0 {
		s += strings.Repeat(" ", g)
	}
	return s
}

// cell, metni w hücreye sığdırır (kısaltır, "…" ekler) ve hizalar.
func cell(s string, w int, a chart.Align) string {
	return chart.Pad(chart.Truncate(s, w), w, a)
}

// side, iki sütunu yan yana dizer (sol sütun lw hücreye tamamlanır).
func side(left, right []string, lw, gap int) []string {
	n := len(left)
	if len(right) > n {
		n = len(right)
	}
	out := make([]string, n)
	for i := 0; i < n; i++ {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		out[i] = pad(l, lw) + strings.Repeat(" ", gap) + r
	}
	return out
}

// wrapText, metni w genişliğe satır satır böler (sözcük sınırında, gerekirse zorla).
func wrapText(s string, w int) []string {
	if w < 4 {
		w = 4
	}
	var out []string
	for _, para := range strings.Split(s, "\n") {
		if para == "" {
			out = append(out, "")
			continue
		}
		out = append(out, strings.Split(ansi.Wrap(para, w, ""), "\n")...)
	}
	return out
}

// clamp, v'yi [lo, hi] aralığına sıkıştırır (hi < lo ise lo).
func clamp(v, lo, hi int) int {
	if hi < lo {
		hi = lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
