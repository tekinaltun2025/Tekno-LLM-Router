package chart

import (
	"strings"
	"testing"
	"time"
)

func TestWidthTurkishAndBoxChars(t *testing.T) {
	for _, s := range []string{"çğıöşü", "ÇĞİÖŞÜ", "İstanbul", "▁▂▃▄▅▆▇█", "│└─"} {
		if got, want := Width(s), len([]rune(s)); got != want {
			t.Errorf("Width(%q) = %d, want %d", s, got, want)
		}
	}
	if got := Width("i̇"); got != 1 { // birleştirici nokta genişlik katmaz
		t.Errorf("combining dot: %d", got)
	}
	if got := Width("日本"); got != 4 {
		t.Errorf("wide: %d", got)
	}
	if got := Width("\x1b[31mkırmızı\x1b[0m"); got != 7 {
		t.Errorf("ansi: %d", got)
	}
}

func TestTruncate(t *testing.T) {
	if got := Truncate("şeker çok güzel", 6); got != "şeker…" || Width(got) != 6 {
		t.Errorf("got %q", got)
	}
	if got := Truncate("kısa", 10); got != "kısa" {
		t.Errorf("got %q", got)
	}
	if got := Truncate("abc", 0); got != "" {
		t.Errorf("got %q", got)
	}
	got := Truncate("\x1b[32mabcdefgh\x1b[0m", 4)
	if StripANSI(got) != "abc…" || !strings.HasSuffix(got, "\x1b[0m…") {
		t.Errorf("ansi truncate %q", got)
	}
}

func TestTableAlignsTurkishText(t *testing.T) {
	tb := Table{
		Headers: []string{"AD", "SAYI"},
		Rows:    [][]string{{"İğdır", "5"}, {"Şırnak çayı", "1234"}, {"a", "7"}},
		Aligns:  []Align{Left, Right},
	}
	lines := tb.Render()
	if len(lines) != 5 {
		t.Fatalf("lines: %q", lines)
	}
	// Sağa hizalı sütun: tüm satırlar aynı görüntü genişliğinde bitmeli.
	w := Width(lines[2])
	for _, l := range lines[2:] {
		if Width(l) != w {
			t.Errorf("row widths differ: %q (%d) vs %d", l, Width(l), w)
		}
	}
	if !strings.HasPrefix(lines[1], "─") {
		t.Errorf("separator: %q", lines[1])
	}
}

func TestTableMaxWidthAndEmpty(t *testing.T) {
	tb := Table{Headers: []string{"A", "B"}, Rows: [][]string{{"çok uzun bir metin burada", "x"}}, MaxWidth: 12}
	for _, l := range tb.Render() {
		if Width(l) > 12 {
			t.Errorf("line too wide (%d): %q", Width(l), l)
		}
	}
	if got := (Table{}).Render(); got != nil {
		t.Errorf("empty table: %q", got)
	}
	// başlıksız tablo ayraç çizmez
	if got := (Table{Rows: [][]string{{"a", "b"}}}).Render(); len(got) != 1 {
		t.Errorf("headerless: %q", got)
	}
}

func TestSparkline(t *testing.T) {
	if got := Sparkline(nil, 10); got != "" {
		t.Errorf("empty: %q", got)
	}
	if got := Sparkline([]float64{0, 0, 0}, 0); got != "▁▁▁" {
		t.Errorf("zeros: %q", got)
	}
	if got := Sparkline([]float64{0, 4, 8}, 0); got != "▁▅█" {
		t.Errorf("ramp: %q", got)
	}
	long := make([]float64, 100)
	for i := range long {
		long[i] = float64(i)
	}
	got := Sparkline(long, 10)
	if len([]rune(got)) != 10 {
		t.Errorf("width 10: %q", got)
	}
	if r := []rune(got); r[0] != '▁' || r[9] != '█' {
		t.Errorf("resampled ramp: %q", got)
	}
	if got := Sparkline([]float64{-5, 3}, 0); got != "▁█" {
		t.Errorf("negative: %q", got)
	}
}

func TestBarChartEdgeCases(t *testing.T) {
	if got := BarChart(BarChartOptions{}); got != nil {
		t.Errorf("empty: %q", got)
	}
	// hepsi sıfır: taban çizgisi, y ekseni "0"
	z := BarChart(BarChartOptions{Values: []float64{0, 0, 0}, Height: 3, Width: 40})
	if len(z) != 4 { // 3 satır + eksen
		t.Fatalf("zeros lines: %q", z)
	}
	if !strings.Contains(z[2], "▁") {
		t.Errorf("zero baseline missing: %q", z)
	}
	// sıfırdan büyük küçük değer en az 1/8 görünür
	s := BarChart(BarChartOptions{Values: []float64{1000, 1}, Height: 2, Width: 40})
	if !strings.Contains(s[1], "▁") {
		t.Errorf("tiny value invisible: %q", s)
	}
	// genişlik seriden küçük: sütunlar indirgenir, satırlar genişliğe sığar
	vals := make([]float64, 60)
	for i := range vals {
		vals[i] = float64(i % 7)
	}
	narrow := BarChart(BarChartOptions{Values: vals, Height: 4, Width: 20, Labels: make([]string, 60)})
	for _, l := range narrow {
		if Width(l) > 20 {
			t.Errorf("line wider than 20 (%d): %q", Width(l), l)
		}
	}
	// tek değer
	one := BarChart(BarChartOptions{Values: []float64{5}, Height: 2})
	if len(one) != 3 || !strings.Contains(one[0], "█") {
		t.Errorf("single: %q", one)
	}
	// çok dar genişlik (gövde + eksen bile sığmaz) çökmemeli
	_ = BarChart(BarChartOptions{Values: vals, Height: 3, Width: 3})
}

func TestBarChartLabels(t *testing.T) {
	out := BarChart(BarChartOptions{Values: []float64{1, 2, 3, 4}, Labels: []string{"a", "b", "c", "d"}, Height: 2})
	last := out[len(out)-1]
	if !strings.Contains(last, "a") || !strings.HasSuffix(last, "d") {
		t.Errorf("labels: %q", last)
	}
}

func TestHBars(t *testing.T) {
	if got := HBars(nil, 40, Style{}); got != nil {
		t.Errorf("empty: %q", got)
	}
	items := []HBarItem{{"model-uzun-ad-çok-uzun", 100, "100"}, {"ş", 0, "0"}, {"küçük", 0.1, "0.1"}}
	lines := HBars(items, 40, Style{})
	if len(lines) != 3 {
		t.Fatalf("%q", lines)
	}
	for _, l := range lines {
		if Width(l) > 40 {
			t.Errorf("too wide (%d): %q", Width(l), l)
		}
	}
	if !strings.Contains(lines[0], "█") || strings.Contains(lines[1], "█") {
		t.Errorf("bars: %q", lines)
	}
	if !strings.Contains(lines[2], "▏") { // en az 1/8
		t.Errorf("tiny bar: %q", lines[2])
	}
	// çok dar: çökmez
	_ = HBars(items, 5, Style{})
	// hepsi sıfır
	if l := HBars([]HBarItem{{"a", 0, "0"}}, 30, Style{}); len(l) != 1 || strings.Contains(l[0], "█") {
		t.Errorf("zero: %q", l)
	}
}

func TestStyleDisabledAndNoColor(t *testing.T) {
	env := map[string]string{}
	get := func(k string) string { return env[k] }
	if s := NewStyle(false, get); s.Enabled || s.Red("x") != "x" {
		t.Error("non-terminal must be plain")
	}
	if s := NewStyle(true, get); !s.Enabled || s.Red("x") != "\x1b[31mx\x1b[0m" {
		t.Error("terminal must colour")
	}
	env["NO_COLOR"] = "1"
	if s := NewStyle(true, get); s.Enabled {
		t.Error("NO_COLOR must disable")
	}
	delete(env, "NO_COLOR")
	env["TERM"] = "dumb"
	if s := NewStyle(true, get); s.Enabled {
		t.Error("TERM=dumb must disable")
	}
}

func TestFormat(t *testing.T) {
	cases := map[float64]string{0: "0", 7: "7", 999: "999", 1000: "1k", 1234: "1.2k", 15000: "15k", 2_500_000: "2.5M", 3e9: "3B", 1.5: "1.5"}
	for in, want := range cases {
		if got := Compact(in); got != want {
			t.Errorf("Compact(%v) = %q, want %q", in, got, want)
		}
	}
	if got := USD(0); got != "$0" {
		t.Error(got)
	}
	if got := USD(0.0012); got != "$0.0012" {
		t.Error(got)
	}
	if got := USD(1.234); got != "$1.23" {
		t.Error(got)
	}
	if got := USD(12345.6); got != "$12346" {
		t.Error(got)
	}
	if got := DurationMS(850); got != "850 ms" {
		t.Error(got)
	}
	if got := DurationMS(2400); got != "2.4 s" {
		t.Error(got)
	}
	if got := DurationMS(65_000); got != "1m 5s" {
		t.Error(got)
	}
	if got := Uptime(3*24*time.Hour + 4*time.Hour); got != "3d 4h" {
		t.Error(got)
	}
	if got := Uptime(-time.Second); got != "0s" {
		t.Error(got)
	}
	if got := Percent(0.256); got != "26%" {
		t.Error(got)
	}
}
