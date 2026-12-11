package chart

import (
	"strings"
)

var vblocks = []rune{' ', '▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}
var hblocks = []rune{' ', '▏', '▎', '▍', '▌', '▋', '▊', '▉', '█'}

// resample, seriyi n kovaya indirger (kova içi ortalama). len(v) <= n ise aynen döner.
func resample(v []float64, n int) []float64 {
	if n <= 0 || len(v) <= n {
		return v
	}
	out := make([]float64, n)
	for i := 0; i < n; i++ {
		lo := i * len(v) / n
		hi := (i + 1) * len(v) / n
		if hi <= lo {
			hi = lo + 1
		}
		sum := 0.0
		for _, x := range v[lo:hi] {
			sum += x
		}
		out[i] = sum / float64(hi-lo)
	}
	return out
}

func maxOf(v []float64) float64 {
	m := 0.0
	for _, x := range v {
		if x > m {
			m = x
		}
	}
	return m
}

// Sparkline, tek satırlık mini grafiktir (▁▂▃▄▅▆▇█). width > 0 ve seri daha
// uzunsa seri o kadar sütuna indirgenir. Boş seri "" verir; hepsi 0 ise düz
// taban çizgisi (▁) çizilir. Negatif değerler 0 sayılır.
func Sparkline(values []float64, width int) string {
	v := resample(values, width)
	if len(v) == 0 {
		return ""
	}
	max := maxOf(v)
	var b strings.Builder
	for _, x := range v {
		if x <= 0 || max <= 0 {
			b.WriteRune(vblocks[1])
			continue
		}
		lvl := int(x/max*7 + 0.5)
		if lvl < 0 {
			lvl = 0
		}
		if lvl > 7 {
			lvl = 7
		}
		b.WriteRune(vblocks[lvl+1])
	}
	return b.String()
}

// BarChartOptions, dikey çubuk grafik ayarlarıdır.
type BarChartOptions struct {
	Values []float64
	// Labels, x ekseni etiketleri (Values ile aynı uzunlukta olabilir; yalnız ilk
	// ve son gösterilir). Boş olabilir.
	Labels []string
	// Height, çubuk alanının satır sayısı (varsayılan 8, en az 2).
	Height int
	// Width, toplam en fazla genişlik (y ekseni dahil). 0 = sınırsız.
	Width int
	// Format, y ekseni etiketini biçimler (nil ise sade tam sayı).
	Format func(float64) string
	Style  Style
}

// BarChart, değerleri blok karakterlerle çok satırlı dikey çubuk grafik olarak
// çizer. Boş seri nil verir. Hepsi 0 ise tabanda ▁ çizgisi çıkar. Sıfırdan büyük
// her değer en az 1/8 satır yükseklikte görünür. Seri çizim genişliğinden uzunsa
// sütunlar ortalamayla indirgenir; sığarsa çubukların arasına boşluk konur.
func BarChart(o BarChartOptions) []string {
	if len(o.Values) == 0 {
		return nil
	}
	height := o.Height
	if height < 2 {
		height = 8
	}
	f := o.Format
	if f == nil {
		f = func(x float64) string { return Compact(x) }
	}
	max := maxOf(o.Values)
	topLabel, zeroLabel := f(max), f(0)
	gutter := Width(topLabel)
	if w := Width(zeroLabel); w > gutter {
		gutter = w
	}
	plotW := 0 // çubuk alanının en fazla genişliği
	if o.Width > 0 {
		plotW = o.Width - gutter - 1 // 1: eksen çizgisi
		if plotW < 1 {
			plotW = 1
		}
	}
	vals := o.Values
	labels := o.Labels
	step := 1 // sütun başına hücre (1: bitişik, 2: aralıklı)
	if plotW > 0 && len(vals) > plotW {
		vals = resample(vals, plotW)
		if len(o.Labels) == len(o.Values) {
			labels = []string{o.Labels[0], o.Labels[len(o.Labels)-1]}
		}
	} else if plotW == 0 || len(vals)*2 <= plotW {
		step = 2
	}
	rowMax := float64(height * 8)
	heights := make([]int, len(vals))
	for i, v := range vals {
		if v <= 0 || max <= 0 {
			continue
		}
		h := int(v/max*rowMax + 0.5)
		if h < 1 {
			h = 1
		}
		heights[i] = h
	}
	cellFor := func(i int) string {
		return strings.Repeat(" ", step-1)
	}
	bar := func(ch rune) string {
		return o.Style.Cyan(string(ch))
	}
	var lines []string
	for r := 0; r < height; r++ {
		var b strings.Builder
		label := ""
		switch r {
		case 0:
			label = topLabel
		case height - 1:
			label = zeroLabel
		}
		b.WriteString(o.Style.Dim(Pad(label, gutter, Right) + "│"))
		below := (height - 1 - r) * 8
		for i := range vals {
			fill := heights[i] - below
			if fill < 0 {
				fill = 0
			}
			if fill > 8 {
				fill = 8
			}
			ch := vblocks[fill]
			if r == height-1 && fill == 0 && max <= 0 {
				ch = vblocks[1] // hepsi sıfır: taban çizgisi
			}
			if ch == ' ' {
				b.WriteRune(' ')
			} else {
				b.WriteString(bar(ch))
			}
			b.WriteString(cellFor(i))
		}
		lines = append(lines, strings.TrimRight(b.String(), " "))
	}
	cols := len(vals) * step
	axis := strings.Repeat(" ", gutter) + "└" + strings.Repeat("─", cols)
	lines = append(lines, o.Style.Dim(axis))
	if len(labels) > 0 {
		first, last := labels[0], labels[len(labels)-1]
		lw := cols
		line := strings.Repeat(" ", gutter+1) + first
		if len(labels) > 1 {
			gap := lw - Width(first) - Width(last)
			if gap >= 1 {
				line += strings.Repeat(" ", gap) + last
			}
		}
		lines = append(lines, o.Style.Dim(line))
	}
	return lines
}

// HBarItem, yatay sıralı çubuğun bir satırıdır.
type HBarItem struct {
	Label string
	Value float64
	Text  string // sağda gösterilen değer metni
}

// HBars, sıralı yatay çubukları çizer: "etiket ████▌ değer". width toplam en
// fazla genişliktir (0 = 60). Çubuk en büyük değere göre ölçeklenir; sıfırdan
// büyük değer en az 1/8 hücre görünür. Dar genişlikte etiket kısaltılır.
func HBars(items []HBarItem, width int, style Style) []string {
	if len(items) == 0 {
		return nil
	}
	if width <= 0 {
		width = 60
	}
	labW, txtW, max := 0, 0, 0.0
	for _, it := range items {
		if w := Width(it.Label); w > labW {
			labW = w
		}
		if w := Width(it.Text); w > txtW {
			txtW = w
		}
		if it.Value > max {
			max = it.Value
		}
	}
	const minBar = 4
	// etiket + boşluk + çubuk + boşluk + metin
	if labW > width/3 {
		labW = width / 3
	}
	if labW < 3 {
		labW = 3
	}
	barW := width - labW - txtW - 2
	if barW < minBar {
		barW = minBar
	}
	var out []string
	for _, it := range items {
		eighths := 0
		if it.Value > 0 && max > 0 {
			eighths = int(it.Value/max*float64(barW*8) + 0.5)
			if eighths < 1 {
				eighths = 1
			}
		}
		full, part := eighths/8, eighths%8
		bar := strings.Repeat("█", full)
		if part > 0 {
			bar += string(hblocks[part])
		}
		barPadded := bar + strings.Repeat(" ", barW-Width(bar))
		line := Pad(Truncate(it.Label, labW), labW, Left) + " " + style.Cyan(barPadded) + " " + Pad(it.Text, txtW, Right)
		out = append(out, strings.TrimRight(line, " "))
	}
	return out
}
