package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/tekinaltun/llm-router/internal/cli/chart"
)

// choice, pencere altındaki bir seçenektir ("y evet", "r yenile"...).
type choice struct {
	key   string // keyName biçimi: "y", "esc", "enter"...
	label string
	fn    func(Model) (Model, tea.Cmd) // nil: yalnız pencereyi kapatır
	keep  bool                         // true: pencere açık kalır (örn. panoya kopyala)
}

type pickItem struct{ key, label string }

type picker struct {
	all    []pickItem
	filter *input
	l      list
	empty  string
	onPick func(Model, pickItem) (Model, tea.Cmd)
}

// dialog, tek bir kalıplı penceredir: bilgi/onay (body + choices), form (inputs)
// ya da seçici (picker). Pencere açıkken tuşlar yalnız ona gider.
type dialog struct {
	title     string
	body      []string
	scroll    int
	choices   []choice
	quitGuard bool // "kaydedilmemiş değişiklik" soruları; Ctrl+C ikinci kez çıkar

	labels []string
	inputs []*input
	focus  int
	note   string // formda giriş altındaki uyarı/hata
	submit func(Model, []string) (Model, tea.Cmd)
	// footer, form/seçici için alt ipucu (boşsa varsayılan)
	footer string

	picker *picker
	wide   bool
}

// confirmDialog, evet/hayır penceresi kurar; evet seçilirse yes çalışır.
func (m Model) confirmDialog(title, text string, yes func(Model) (Model, tea.Cmd)) *dialog {
	return &dialog{title: title, body: []string{text}, choices: []choice{
		{key: "y", label: m.T("tui_yes"), fn: yes},
		{key: "n", label: m.T("tui_cancel")},
	}}
}

func (m Model) infoDialog(title string, lines []string, extra ...choice) *dialog {
	return &dialog{title: title, body: lines, choices: extra, wide: true}
}

// formDialog, bir ya da daha çok giriş alanlı pencere kurar.
func (m Model) formDialog(title string, note string, labels []string, masks []bool, vals []string, submit func(Model, []string) (Model, tea.Cmd)) *dialog {
	d := &dialog{title: title, labels: labels, submit: submit}
	if note != "" {
		d.body = []string{note}
	}
	for i := range labels {
		v := ""
		if i < len(vals) {
			v = vals[i]
		}
		d.inputs = append(d.inputs, newInput(v, i < len(masks) && masks[i]))
	}
	return d
}

func (d *dialog) values() []string {
	out := make([]string, len(d.inputs))
	for i, in := range d.inputs {
		out[i] = in.effective()
	}
	return out
}

// pickerDialog, yazdıkça süzülen seçim penceresi kurar.
func (m Model) pickerDialog(title string, items []pickItem, empty string, onPick func(Model, pickItem) (Model, tea.Cmd)) *dialog {
	return &dialog{title: title, wide: true, picker: &picker{all: items, filter: newInput("", false), empty: empty, onPick: onPick}}
}

func (p *picker) shown() []pickItem {
	q := strings.ToLower(strings.TrimSpace(p.filter.value()))
	if q == "" {
		return p.all
	}
	var out []pickItem
	for _, it := range p.all {
		if strings.Contains(strings.ToLower(it.label), q) || strings.Contains(strings.ToLower(it.key), q) {
			out = append(out, it)
		}
	}
	return out
}

// dlgDims, pencerenin iç genişliğini ve içerik yüksekliği sınırını verir.
func (m Model) dlgDims(d *dialog) (iw, maxContent int) {
	iw = 60
	if d.wide {
		iw = 78
	}
	iw = min(iw, m.w-6)
	maxContent = max(3, m.bodyH()-2)
	return
}

// closeDialog, pencereyi kapatır.
func (m Model) closeDialog() Model {
	m.dlg = nil
	return m
}

// dialogKey, açık pencereye giden tuşları işler.
func (m Model) dialogKey(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	d := m.dlg
	k := keyName(msg)
	switch {
	case d.picker != nil:
		return m.pickerKey(d, msg, k)
	case len(d.inputs) > 0:
		switch k {
		case "esc":
			return m.closeDialog(), nil
		case "enter":
			if d.focus < len(d.inputs)-1 {
				d.focus++
				return m, nil
			}
			vals := d.values()
			m = m.closeDialog()
			return d.submit(m, vals)
		case "tab", "down":
			d.focus = (d.focus + 1) % len(d.inputs)
			return m, nil
		case "shift+tab", "up":
			d.focus = (d.focus + len(d.inputs) - 1) % len(d.inputs)
			return m, nil
		}
		d.inputs[d.focus].handle(msg)
		d.note = ""
		return m, nil
	}
	for _, c := range d.choices {
		if c.key == k {
			if c.keep && c.fn != nil {
				return c.fn(m)
			}
			m = m.closeDialog()
			if c.fn == nil {
				return m, nil
			}
			return c.fn(m)
		}
	}
	switch k {
	case "esc", "q", "enter":
		return m.closeDialog(), nil
	case "up", "k":
		d.scroll--
	case "down", "j":
		d.scroll++
	case "pgup":
		d.scroll -= 10
	case "pgdown":
		d.scroll += 10
	case "home":
		d.scroll = 0
	case "end":
		d.scroll = 1 << 20
	}
	all, viewH := m.infoLines(d)
	d.scroll = clamp(d.scroll, 0, max(0, len(all)-viewH))
	return m, nil
}

// infoLines, bilgi penceresinin sarılmış gövdesini ve görünür satır sayısını verir.
func (m Model) infoLines(d *dialog) ([]string, int) {
	iw, maxC := m.dlgDims(d)
	var all []string
	for _, l := range d.body {
		all = append(all, wrapText(l, iw-2)...)
	}
	return all, max(1, maxC-1)
}

func (m Model) pickerKey(d *dialog, msg tea.KeyPressMsg, k string) (Model, tea.Cmd) {
	p := d.picker
	_, maxC := m.dlgDims(d)
	rows := max(1, maxC-3)
	items := p.shown()
	switch k {
	case "esc":
		return m.closeDialog(), nil
	case "enter":
		if len(items) == 0 {
			return m, nil
		}
		it := items[clamp(p.l.cur, 0, len(items)-1)]
		m = m.closeDialog()
		return p.onPick(m, it)
	case "up":
		p.l.move(-1, len(items), rows)
	case "down":
		p.l.move(1, len(items), rows)
	case "pgup":
		p.l.move(-rows, len(items), rows)
	case "pgdown":
		p.l.move(rows, len(items), rows)
	default:
		before := p.filter.value()
		if p.filter.handle(msg) && p.filter.value() != before {
			p.l = list{}
		}
	}
	return m, nil
}

// onPaste, yapıştırılan metni odaktaki girişe verir.
func (m Model) onPaste(msg tea.PasteMsg) (Model, tea.Cmd) {
	switch {
	case m.dlg != nil && len(m.dlg.inputs) > 0:
		m.dlg.inputs[m.dlg.focus].paste(msg.Content)
	case m.dlg != nil && m.dlg.picker != nil:
		m.dlg.picker.filter.paste(msg.Content)
		m.dlg.picker.l = list{}
	case m.dlg == nil:
		if in := m.captureInput(); in != nil {
			in.paste(msg.Content)
		}
	}
	return m, nil
}

// --- çizim ------------------------------------------------------------------

// renderDialog, pencere kutusunu ve sol/üst konumunu (gövde alanına göre) verir.
func (m Model) renderDialog() (box []string, x, y int) {
	d := m.dlg
	iw, maxC := m.dlgDims(d)
	tw := iw - 2
	var content []string
	footer := ""

	addBody := func(lines []string, width int) []string {
		var out []string
		for _, l := range lines {
			out = append(out, wrapText(l, width)...)
		}
		return out
	}

	switch {
	case d.picker != nil:
		p := d.picker
		items := p.shown()
		rows := max(1, maxC-3)
		pl := p.l
		pl.fix(len(items), rows)
		content = append(content, m.T("tui_filter")+": "+p.filter.render(tw-len(m.T("tui_filter"))-2, true, m.st))
		content = append(content, m.st.Dim(strings.Repeat("─", tw)))
		lo, hi := pl.window(len(items), rows)
		if len(items) == 0 {
			content = append(content, m.st.Dim(p.empty))
		}
		for i := lo; i < hi; i++ {
			line := cell(items[i].label, tw-2, chart.Left)
			if i == pl.cur {
				content = append(content, m.st.Rev("▸ "+plain(line)))
			} else {
				content = append(content, "  "+line)
			}
		}
		footer = d.footer
		if footer == "" {
			footer = m.T("tui_picker_hint")
		}
		if len(items) > rows {
			footer = joinNonEmpty(" · ", itoa(pl.cur+1)+"/"+itoa(len(items)), footer)
		}
	case len(d.inputs) > 0:
		content = addBody(d.body, tw)
		if len(content) > 0 {
			content = append(content, "")
		}
		for i, in := range d.inputs {
			if i < len(d.labels) {
				content = append(content, m.st.Dim(d.labels[i]))
			}
			mark := "  "
			if i == d.focus {
				mark = m.st.Accent("› ")
			}
			content = append(content, mark+in.render(tw-2, i == d.focus, m.st))
		}
		if d.note != "" {
			content = append(content, "")
			content = append(content, addBody([]string{m.st.Warn(d.note)}, tw)...)
		}
		footer = d.footer
		if footer == "" {
			// Enter son alanda gönderir, öncekilerde sonraki alana geçer
			switch {
			case len(d.inputs) == 1:
				footer = m.T("tui_form_hint")
			case d.focus < len(d.inputs)-1:
				footer = m.T("tui_form_hint_next")
			default:
				footer = m.T("tui_form_hint_submit")
			}
		}
	default:
		all, viewH := m.infoLines(d)
		var choices []string
		for _, c := range d.choices {
			choices = append(choices, c.key+" "+c.label)
		}
		footer = strings.Join(choices, " · ")
		if len(d.choices) > 0 && !hasKey(d.choices, "esc") {
			footer = joinNonEmpty(" · ", footer, "Esc "+m.T("tui_close"))
		} else if len(d.choices) == 0 {
			footer = "Esc " + m.T("tui_close")
		}
		if len(all) > viewH {
			sc := clamp(d.scroll, 0, len(all)-viewH)
			content = all[sc : sc+viewH]
			footer = joinNonEmpty(" · ", itoa(sc+1)+"-"+itoa(sc+viewH)+"/"+itoa(len(all))+" ↑↓", footer)
		} else {
			content = all
		}
	}
	if len(content) > maxC-1 {
		content = content[:maxC-1]
	}
	content = append(content, m.st.Dim(fit(footer, tw)))

	title := " " + chart.Truncate(d.title, iw-4) + " "
	top := m.st.Dim("┌─") + m.st.AccentBold(title) + m.st.Dim(strings.Repeat("─", max(0, iw+2-2-dw(title)-1))+"┐")
	box = append(box, top)
	for _, l := range content {
		box = append(box, m.st.Dim("│")+" "+pad(l, tw)+" "+m.st.Dim("│"))
	}
	box = append(box, m.st.Dim("└"+strings.Repeat("─", iw)+"┘"))
	bw := iw + 2
	x = max(0, (m.w-bw)/2)
	y = max(0, (m.bodyH()-len(box))/2)
	return
}

func hasKey(cs []choice, k string) bool {
	for _, c := range cs {
		if c.key == k {
			return true
		}
	}
	return false
}

// overlay, kutuyu satırların üstüne (x, y) konumunda bindirir.
func overlay(lines []string, box []string, x, y, w int) []string {
	for i, b := range box {
		r := y + i
		if r < 0 || r >= len(lines) {
			continue
		}
		bg := lines[r]
		if g := w - dw(bg); g > 0 {
			bg += strings.Repeat(" ", g)
		}
		bw := dw(b)
		left := ansi.Cut(bg, 0, x)
		right := ansi.Cut(bg, x+bw, w)
		lines[r] = left + "\x1b[0m" + b + "\x1b[0m" + right
	}
	return lines
}
