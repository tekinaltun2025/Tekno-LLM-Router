package tui

import (
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

// keyName, tuş adını tek biçime getirir ("space", "enter", "shift+up", "K"...).
func keyName(msg tea.KeyPressMsg) string {
	s := msg.String()
	if s == " " {
		return "space"
	}
	return s
}

// input, tek satırlık metin girişidir. mask true ise içerik hiçbir zaman çizilmez
// (yalnız her karakter için bir "•"); sağlayıcı anahtarı ve parolalar için.
type input struct {
	v    []rune
	c    int
	mask bool
	max  int // 0 = sınırsız
	// ph, boşken soluk gösterilen ve boş gönderilirse kullanılan varsayılandır
	// (yazmaya başlayınca yerini kullanıcının metni alır; metne eklenmez).
	ph string
}

func newInput(val string, mask bool) *input {
	in := &input{mask: mask}
	in.set(val)
	return in
}

func (in *input) set(s string) {
	in.v = []rune(s)
	in.c = len(in.v)
}

func (in *input) value() string { return string(in.v) }

// effective, boşsa varsayılanı (ph) verir.
func (in *input) effective() string {
	if len(in.v) == 0 {
		return in.ph
	}
	return string(in.v)
}

func (in *input) insert(s string) {
	var add []rune
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' {
			r = ' '
		}
		if unicode.IsControl(r) {
			continue
		}
		add = append(add, r)
	}
	if in.max > 0 && len(in.v)+len(add) > in.max {
		add = add[:max(0, in.max-len(in.v))]
	}
	if len(add) == 0 {
		return
	}
	nv := make([]rune, 0, len(in.v)+len(add))
	nv = append(nv, in.v[:in.c]...)
	nv = append(nv, add...)
	nv = append(nv, in.v[in.c:]...)
	in.v = nv
	in.c += len(add)
}

// handle, tuşu işler; tüketildiyse true verir.
func (in *input) handle(msg tea.KeyPressMsg) bool {
	switch keyName(msg) {
	case "left":
		in.c = max(0, in.c-1)
	case "right":
		in.c = min(len(in.v), in.c+1)
	case "home", "ctrl+a":
		in.c = 0
	case "end", "ctrl+e":
		in.c = len(in.v)
	case "backspace":
		if in.c > 0 {
			in.v = append(in.v[:in.c-1], in.v[in.c:]...)
			in.c--
		}
	case "delete", "ctrl+d":
		if in.c < len(in.v) {
			in.v = append(in.v[:in.c], in.v[in.c+1:]...)
		}
	case "ctrl+u":
		in.v = in.v[in.c:]
		in.c = 0
	case "ctrl+k":
		in.v = in.v[:in.c]
	case "ctrl+w":
		i := in.c
		for i > 0 && in.v[i-1] == ' ' {
			i--
		}
		for i > 0 && in.v[i-1] != ' ' {
			i--
		}
		in.v = append(in.v[:i], in.v[in.c:]...)
		in.c = i
	default:
		k := msg.Key()
		if k.Text != "" && k.Mod&(tea.ModCtrl|tea.ModAlt) == 0 {
			in.insert(k.Text)
			return true
		}
		return false
	}
	return true
}

func (in *input) paste(s string) { in.insert(s) }

// render, girişi w hücrede çizer; focused ise imleci ters renkle gösterir.
func (in *input) render(w int, focused bool, st sty) string {
	if w < 2 {
		return ""
	}
	if len(in.v) == 0 && in.ph != "" {
		ph := []rune(in.ph)
		if !focused {
			return pad(st.Dim(string(ph)), w)
		}
		return pad(st.Rev(" ")+st.Dim(string(ph)), w)
	}
	disp := in.v
	if in.mask {
		disp = []rune(strings.Repeat("•", len(in.v)))
	}
	cur := in.c
	// imleç görünür kalsın diye yatay kaydır
	start := 0
	if cur > w-2 {
		start = cur - (w - 2)
	}
	end := min(len(disp), start+w-1)
	if end < start {
		end = start
	}
	seg := string(disp[start:end])
	if !focused {
		return pad(seg, w)
	}
	rel := cur - start
	r := []rune(seg)
	ch := " "
	if rel < len(r) {
		ch = string(r[rel])
	}
	out := string(r[:min(rel, len(r))]) + st.Rev(ch)
	if rel+1 <= len(r) {
		out += string(r[min(rel+1, len(r)):])
	}
	return pad(out, w)
}

// list, kaydırmalı bir listenin imleç ve kaydırma durumudur.
type list struct{ cur, off int }

// fix, imleci ve kaydırmayı n öğe ve h görünür satır için düzeltir.
func (l *list) fix(n, h int) {
	if n <= 0 {
		l.cur, l.off = 0, 0
		return
	}
	l.cur = clamp(l.cur, 0, n-1)
	if h < 1 {
		h = 1
	}
	if l.cur < l.off {
		l.off = l.cur
	}
	if l.cur >= l.off+h {
		l.off = l.cur - h + 1
	}
	l.off = clamp(l.off, 0, max(0, n-h))
}

// move, imleci d satır oynatır.
func (l *list) move(d, n, h int) {
	l.cur += d
	l.fix(n, h)
}

// scroll, imleci değil yalnız görünümü kaydırır (fare tekerleği); imleç görünür kalır.
func (l *list) scroll(d, n, h int) {
	l.off = clamp(l.off+d, 0, max(0, n-h))
	if l.cur < l.off {
		l.cur = l.off
	}
	if l.cur >= l.off+h {
		l.cur = l.off + h - 1
	}
	l.cur = clamp(l.cur, 0, max(0, n-1))
}

// window, görünür öğe aralığını verir.
func (l list) window(n, h int) (int, int) {
	lo := clamp(l.off, 0, max(0, n-h))
	return lo, min(n, lo+h)
}
