package chart

import "strings"

// Table, hizalı sütunlu metin tablosudur. Sütun genişliği görüntü genişliğinden
// hesaplanır (Türkçe harfler ve kutu karakterleri hizayı bozmaz). MaxWidth > 0
// ise toplam genişlik buna sığana dek en geniş sütunlar "…" ile kısaltılır.
type Table struct {
	Headers  []string
	Rows     [][]string
	Aligns   []Align // eksikse Left
	MaxWidth int
	Style    Style
}

const colGap = 2

// Render, tabloyu satır satır verir (sondaki boşluklar kırpılır). Başlık yoksa
// ayraç çizgisi de çizilmez.
func (t Table) Render() []string {
	cols := len(t.Headers)
	for _, r := range t.Rows {
		if len(r) > cols {
			cols = len(r)
		}
	}
	if cols == 0 {
		return nil
	}
	widths := make([]int, cols)
	cell := func(r []string, i int) string {
		if i < len(r) {
			return strings.ReplaceAll(strings.ReplaceAll(r[i], "\n", " "), "\t", " ")
		}
		return ""
	}
	for i := 0; i < cols; i++ {
		widths[i] = Width(cell(t.Headers, i))
		for _, r := range t.Rows {
			if w := Width(cell(r, i)); w > widths[i] {
				widths[i] = w
			}
		}
	}
	if t.MaxWidth > 0 {
		shrink(widths, t.MaxWidth)
	}
	align := func(i int) Align {
		if i < len(t.Aligns) {
			return t.Aligns[i]
		}
		return Left
	}
	line := func(r []string, style func(string) string) string {
		parts := make([]string, cols)
		for i := 0; i < cols; i++ {
			c := Truncate(cell(r, i), widths[i])
			parts[i] = Pad(c, widths[i], align(i))
			if style != nil {
				parts[i] = style(parts[i])
			}
		}
		return strings.TrimRight(strings.Join(parts, strings.Repeat(" ", colGap)), " ")
	}
	var out []string
	if len(t.Headers) > 0 {
		out = append(out, line(t.Headers, t.Style.Bold))
		total := colGap * (cols - 1)
		for _, w := range widths {
			total += w
		}
		out = append(out, t.Style.Dim(strings.Repeat("─", total)))
	}
	for _, r := range t.Rows {
		out = append(out, line(r, nil))
	}
	return out
}

// shrink, toplam genişlik max'a sığana dek en geniş sütunu birer hücre daraltır
// (sütun başına en az 4 hücre, daha dar olamıyorsa durur).
func shrink(widths []int, max int) {
	const minCol = 4
	total := colGap * (len(widths) - 1)
	for _, w := range widths {
		total += w
	}
	for total > max {
		idx := -1
		for i, w := range widths {
			if w > minCol && (idx < 0 || w > widths[idx]) {
				idx = i
			}
		}
		if idx < 0 {
			return
		}
		widths[idx]--
		total--
	}
}
