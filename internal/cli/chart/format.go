package chart

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// Compact, büyük sayıları kısaltır: 999, 1.2k, 3.4M, 5.6B. Küçük sayılarda
// gereksiz ondalık göstermez.
func Compact(v float64) string {
	a := math.Abs(v)
	switch {
	case a >= 1e9:
		return trimZero(v/1e9) + "B"
	case a >= 1e6:
		return trimZero(v/1e6) + "M"
	case a >= 1e3:
		return trimZero(v/1e3) + "k"
	}
	if v == math.Trunc(v) {
		return strconv.FormatInt(int64(v), 10)
	}
	return trimZero(v)
}

// trimZero, en çok bir ondalıkla yazar ve sondaki ".0"ı atar.
func trimZero(v float64) string {
	s := strconv.FormatFloat(v, 'f', 1, 64)
	return strings.TrimSuffix(s, ".0")
}

// Count, bir adedi (istek, token) kısa biçimde yazar.
func Count(n int64) string { return Compact(float64(n)) }

// Tokens, token sayısını kısa biçimde yazar.
func Tokens(n int64) string { return Compact(float64(n)) }

// USD, dolar tutarını yazar: 0 → $0; çok küçük tutarlarda 4 ondalık, küçüklerde
// 2 ondalık, 1000 üstünde binlik kısaltma yok (tam sayı).
func USD(v float64) string {
	if v < 0 {
		return "-" + USD(-v)
	}
	a := v
	switch {
	case a == 0:
		return "$0"
	case a < 0.01:
		return fmt.Sprintf("$%.4f", v)
	case a < 1000:
		return fmt.Sprintf("$%.2f", v)
	}
	return fmt.Sprintf("$%.0f", v)
}

// DurationMS, milisaniyeyi okunur süreye çevirir: 850 ms, 2.4 s, 1 m 5 s.
func DurationMS(ms int64) string {
	switch {
	case ms < 1000:
		return fmt.Sprintf("%d ms", ms)
	case ms < 60_000:
		return trimZero(float64(ms)/1000) + " s"
	}
	d := time.Duration(ms) * time.Millisecond
	return Uptime(d)
}

// Uptime, süreyi iki birimle yazar: 3d 4h, 2h 5m, 4m 10s, 45s.
func Uptime(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	s := int64(d.Seconds())
	days, h, m := s/86400, (s%86400)/3600, (s%3600)/60
	switch {
	case days > 0:
		return fmt.Sprintf("%dd %dh", days, h)
	case h > 0:
		return fmt.Sprintf("%dh %dm", h, m)
	case m > 0:
		return fmt.Sprintf("%dm %ds", m, s%60)
	}
	return fmt.Sprintf("%ds", s)
}

// Percent, 0..1 oranını yüzde olarak yazar.
func Percent(ratio float64) string {
	return strconv.FormatFloat(ratio*100, 'f', 0, 64) + "%"
}
