package tui

import (
	"context"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/tekinaltun/llm-router/internal/cli"
	"github.com/tekinaltun/llm-router/internal/cli/chart"
)

// provUI, sağlayıcılar sekmesinin durumudur.
type provUI struct {
	l         list // sağlayıcılar
	ml        list // seçili sağlayıcının modelleri
	focus     int  // 0 sol (sağlayıcılar), 1 sağ (modeller)
	filter    *input
	filtering bool
	q         string
}

func (p *provUI) fix(m Model) {
	p.l.fix(len(m.provs), m.provRows())
	p.ml.fix(len(m.provModels()), m.provModelRows())
	if p.focus == 1 && len(m.provModels()) == 0 {
		p.focus = 0
	}
}

func (m Model) provLeftW() int {
	if m.w < 110 {
		return clamp(m.w*3/10, 26, 44)
	}
	return clamp(m.w*2/5, 30, 44)
}

func (m Model) provRows() int { return max(1, m.bodyH()-1) }

func (m Model) selectedProvider() (cli.ProviderView, bool) {
	if m.prov.l.cur < 0 || m.prov.l.cur >= len(m.provs) {
		return cli.ProviderView{}, false
	}
	return m.provs[m.prov.l.cur], true
}

// provModels, seçili sağlayıcının (süzgece uyan) modelleridir.
func (m Model) provModels() []cli.Model {
	pv, ok := m.selectedProvider()
	if !ok {
		return nil
	}
	q := strings.ToLower(m.prov.q)
	var out []cli.Model
	for _, md := range m.models {
		if md.ProviderID() != pv.ID() {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(md.ID()+" "+md.Name()), q) {
			continue
		}
		out = append(out, md)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID() < out[j].ID() })
	return out
}

func (m Model) providerCounts(id string) (on, total int) {
	for _, md := range m.models {
		if md.ProviderID() == id {
			total++
			if md.Enabled() {
				on++
			}
		}
	}
	return
}

func (m Model) keySourceText(pv cli.ProviderView) string {
	switch {
	case pv.AuthNone() && !(pv.KeyOptional() && pv.KeyPresent):
		return m.T("tui_key_none_needed")
	case !pv.KeyPresent:
		return m.st.Warn(m.T("key_missing"))
	case pv.KeyHint != "":
		return pv.KeyLabel(m.tr) + " (" + pv.KeyHint + ")"
	}
	return pv.KeyLabel(m.tr)
}

// provDetail, sağ bölmenin üst ayrıntı satırlarıdır.
func (m Model) provDetail(pv cli.ProviderView, w int) []string {
	state := m.st.Dim(m.T("state_off"))
	if pv.Enabled() {
		state = m.st.Good(m.T("state_on"))
	}
	on, total := m.providerCounts(pv.ID())
	out := []string{
		m.st.Bold(pv.Name()) + m.st.Dim("  "+pv.ID()+" · "+nz(pv.Kind())),
		m.T("lbl_status") + ": " + state + "   " + m.T("lbl_key") + ": " + m.keySourceText(pv),
	}
	if pv.BaseURL() != "" {
		out = append(out, m.T("tui_address")+": "+pv.BaseURL())
	}
	out = append(out, m.T("tui_models_count", on, total))
	return out
}

func (m Model) provModelRows() int {
	pv, ok := m.selectedProvider()
	if !ok {
		return 1
	}
	// ayrıntı satırları + boş + başlık + ayraç
	return max(1, m.bodyH()-len(m.provDetail(pv, 1))-4)
}

func (m Model) provBody() []string {
	if !m.hasProv {
		return []string{" " + m.st.Dim(m.T("tui_loading"))}
	}
	if len(m.provs) == 0 {
		return []string{" " + m.st.Dim(m.T("tui_none"))}
	}
	lw := m.provLeftW()
	rw := m.w - 1 - lw - 3
	// sol
	head := m.st.AccentBold(m.T("tui_tab_providers")) + m.st.Dim(" ("+itoa(len(m.provs))+")")
	if m.prov.focus == 0 {
		head = m.st.Rev(" " + plain(head) + " ")
	}
	left := []string{head}
	lo, hi := m.prov.l.window(len(m.provs), m.provRows())
	for i := lo; i < hi; i++ {
		pv := m.provs[i]
		sym := m.st.Dim("○")
		if pv.Enabled() {
			sym = m.st.Good("●")
		}
		flag := " "
		if !pv.AuthNone() && !pv.KeyPresent {
			flag = m.st.Warn("!")
		}
		on, total := m.providerCounts(pv.ID())
		cnt := chart.Pad(itoa(on)+"/"+itoa(total), 7, chart.Right)
		name := cell(pv.Name(), lw-14, chart.Left)
		line := sym + " " + name + " " + flag + " " + m.st.Dim(cnt)
		if i == m.prov.l.cur && m.prov.focus == 0 {
			left = append(left, m.selectRow(line, lw))
		} else if i == m.prov.l.cur {
			left = append(left, m.st.Bold("▸ "+plain(line)))
		} else {
			left = append(left, m.plainRow(line))
		}
	}
	// sağ
	var right []string
	pv, _ := m.selectedProvider()
	right = append(right, m.provDetail(pv, rw)...)
	right = append(right, "")
	models := m.provModels()
	mh := m.T("tui_models")
	if m.prov.focus == 1 {
		mh = m.st.Rev(" " + mh + " ")
	} else {
		mh = m.st.AccentBold(mh)
	}
	if m.prov.filtering {
		mh += "  " + m.T("tui_filter") + ": " + m.prov.filter.render(max(8, rw-dw(mh)-12), true, m.st)
	} else if m.prov.q != "" {
		mh += m.st.Dim("  " + m.T("tui_filter") + ": " + m.prov.q)
	}
	right = append(right, mh)
	right = append(right, m.st.Dim(strings.Repeat("─", max(1, rw))))
	rows := m.provModelRows()
	lo2, hi2 := m.prov.ml.window(len(models), rows)
	if len(models) == 0 {
		right = append(right, m.st.Dim(m.T("tui_no_models")))
	}
	// Model kimliği öncelikli: sığmıyorsa önce kalite, sonra bağlam sütunu atılır.
	need := 0
	for i := lo2; i < hi2; i++ {
		need = max(need, dw(models[i].ID()))
	}
	avail := rw - 2 - 2 // simge + boşluklar
	tailOf := func(md cli.Model, v int) string {
		ctx := chart.Pad(chart.Compact(cli.Num(md["context_window"])), 6, chart.Right)
		switch v {
		case 0:
			return cell(md.Quality(), 9, chart.Left) + " " + ctx
		case 1:
			return ctx
		}
		return ""
	}
	variant := 2
	for v := 0; v < 3; v++ {
		if len(models) == 0 || need+1+dw(tailOf(models[lo2], v)) <= avail || v == 2 {
			variant = v
			break
		}
	}
	for i := lo2; i < hi2; i++ {
		md := models[i]
		sym := m.st.Good("●")
		switch {
		case md.AutoDisabled():
			sym = m.st.Warn("◌")
		case !md.Enabled():
			sym = m.st.Dim("○")
		}
		tail := tailOf(md, variant)
		nameW := avail
		if tail != "" {
			nameW = avail - 1 - dw(tail)
		}
		line := sym + " " + cell(md.ID(), max(6, nameW), chart.Left)
		if tail != "" {
			line += " " + m.st.Dim(tail)
		}
		if i == m.prov.ml.cur && m.prov.focus == 1 {
			right = append(right, m.selectRow(line, rw))
		} else {
			right = append(right, m.plainRow(line))
		}
	}
	sep := m.st.Dim(" │ ")
	var out []string
	n := max(len(left), len(right))
	n = min(n, m.bodyH())
	for i := 0; i < n; i++ {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		out = append(out, " "+pad(l, lw)+sep+r)
	}
	return out
}

func (m Model) provKey(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	k := keyName(msg)
	if m.prov.filtering {
		switch k {
		case "enter":
			m.prov.filtering = false
		case "esc":
			m.prov.filtering, m.prov.q = false, ""
			m.prov.filter.set("")
			m.prov.ml = list{}
		default:
			if m.prov.filter.handle(msg) {
				m.prov.q = m.prov.filter.value()
				m.prov.ml = list{}
			}
		}
		return m, nil
	}
	api := m.api
	if m.prov.focus == 1 {
		models := m.provModels()
		rows := m.provModelRows()
		switch k {
		case "up", "k":
			m.prov.ml.move(-1, len(models), rows)
		case "down", "j":
			m.prov.ml.move(1, len(models), rows)
		case "pgup":
			m.prov.ml.move(-rows, len(models), rows)
		case "pgdown":
			m.prov.ml.move(rows, len(models), rows)
		case "esc", "left", "h":
			m.prov.focus = 0
		case "/":
			m.prov.filtering = true
		case "space":
			if m.prov.ml.cur < len(models) {
				md := models[m.prov.ml.cur]
				id, on := md.ID(), md.Enabled()
				return m, m.act(func(ctx context.Context) actMsg {
					if err := api.SetModelEnabled(ctx, id, !on); err != nil {
						return actMsg{err: err}
					}
					if on {
						return actMsg{ok: m.T("model_disabled", id), reload: true}
					}
					return actMsg{ok: m.T("model_enabled", id), reload: true}
				})
			}
		}
		return m, nil
	}
	rows := m.provRows()
	n := len(m.provs)
	pv, ok := m.selectedProvider()
	switch k {
	case "up": // "k" burada anahtar girişidir; yukarı yalnız ok tuşuyla
		m.prov.l.move(-1, n, rows)
		m.prov.ml = list{}
	case "down", "j":
		m.prov.l.move(1, n, rows)
		m.prov.ml = list{}
	case "pgup":
		m.prov.l.move(-rows, n, rows)
		m.prov.ml = list{}
	case "pgdown":
		m.prov.l.move(rows, n, rows)
		m.prov.ml = list{}
	case "enter", "right", "l":
		if len(m.provModels()) > 0 {
			m.prov.focus = 1
		}
	case "esc":
		m.prov.q = ""
		m.prov.filter.set("")
	}
	if !ok {
		return m, nil
	}
	id, name := pv.ID(), pv.Name()
	switch k {
	case "space":
		on := pv.Enabled()
		return m, m.act(func(ctx context.Context) actMsg {
			if err := api.SetProviderEnabled(ctx, id, !on); err != nil {
				return actMsg{err: err}
			}
			if on {
				return actMsg{ok: m.T("provider_disabled", name), reload: true}
			}
			return actMsg{ok: m.T("provider_enabled", name), reload: true}
		})
	case "k":
		if pv.AuthNone() && !pv.KeyOptional() {
			return m.say("warn", m.T("tui_key_none_needed"))
		}
		m.dlg = m.formDialog(m.T("tui_setkey_title", name), m.T("tui_setkey_note"), []string{m.T("tui_key_label")},
			[]bool{true}, nil, func(m Model, v []string) (Model, tea.Cmd) {
				key := strings.TrimSpace(v[0])
				if key == "" {
					return m.say("bad", m.T("err_key_empty"))
				}
				return m, m.act(func(ctx context.Context) actMsg {
					hint, err := api.SetProviderKey(ctx, id, key)
					if err != nil {
						return actMsg{err: err}
					}
					return actMsg{ok: m.T("provider_key_saved", name, hint), reload: true}
				})
			})
	case "K":
		m.dlg = m.confirmDialog(name, m.T("confirm_provider_key_delete", name), func(m Model) (Model, tea.Cmd) {
			return m, m.act(func(ctx context.Context) actMsg {
				if err := api.DeleteProviderKey(ctx, id); err != nil {
					return actMsg{err: err}
				}
				return actMsg{ok: m.T("provider_key_deleted", name), reload: true}
			})
		})
	case "t":
		m2, cmd := m.say("ok", m.T("tui_testing", name))
		return m2, tea.Batch(cmd, m.act(func(ctx context.Context) actMsg {
			res, err := api.TestProvider(ctx, id, "", false)
			if err != nil {
				return actMsg{err: err}
			}
			if res.OK {
				txt := m.T("provider_test_ok", name, res.LatencyMS)
				if res.ModelsAdded > 0 {
					txt += " · " + m.T("provider_models_added", res.ModelsAdded)
				}
				return actMsg{ok: txt, reload: res.ModelsAdded > 0}
			}
			return actMsg{dlg: m.infoDialog(m.T("provider_test_fail", name), []string{res.Error})}
		}))
	case "f":
		m2, cmd := m.say("ok", m.T("tui_discovering", name))
		return m2, tea.Batch(cmd, m.act(func(ctx context.Context) actMsg {
			res, err := api.DiscoverProvider(ctx, id)
			if err != nil {
				return actMsg{err: err}
			}
			return actMsg{ok: m.T("provider_discovered", name, res.Total, res.Added, res.Skipped), reload: true}
		}))
	}
	return m, nil
}
