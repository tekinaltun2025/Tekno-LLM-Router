// Package chart, CLI ve (sonraki aşamada) TUI için saf, genişlik duyarlı metin
// çizim yardımcılarıdır: tablo, dikey/yatay çubuk grafik, sparkline, sayı/süre
// biçimleme ve renk katmanı. Hiçbir G/Ç yapmaz; yalnız string üretir.
package chart

import "strings"

// Style, ANSI renk katmanıdır. Enabled false iken tüm yöntemler metni olduğu
// gibi döndürür (terminal değilse ya da NO_COLOR ayarlıysa).
type Style struct{ Enabled bool }

// NewStyle, çıktı terminal ise ve NO_COLOR / TERM=dumb yoksa renkli bir Style verir.
func NewStyle(isTerminal bool, getenv func(string) string) Style {
	if !isTerminal {
		return Style{}
	}
	if getenv != nil {
		if getenv("NO_COLOR") != "" || getenv("TERM") == "dumb" {
			return Style{}
		}
	}
	return Style{Enabled: true}
}

func (s Style) wrap(code, text string) string {
	if !s.Enabled || text == "" {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

func (s Style) Bold(t string) string   { return s.wrap("1", t) }
func (s Style) Dim(t string) string    { return s.wrap("2", t) }
func (s Style) Red(t string) string    { return s.wrap("31", t) }
func (s Style) Green(t string) string  { return s.wrap("32", t) }
func (s Style) Yellow(t string) string { return s.wrap("33", t) }
func (s Style) Cyan(t string) string   { return s.wrap("36", t) }
func (s Style) Gray(t string) string   { return s.wrap("90", t) }

// StripANSI, metindeki ANSI kaçış dizilerini (CSI) kaldırır.
func StripANSI(s string) string {
	if !strings.Contains(s, "\x1b") {
		return s
	}
	var b strings.Builder
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		if rs[i] == 0x1b && i+1 < len(rs) && rs[i+1] == '[' {
			i += 2
			for i < len(rs) && !(rs[i] >= 0x40 && rs[i] <= 0x7e) {
				i++
			}
			continue
		}
		b.WriteRune(rs[i])
	}
	return b.String()
}
