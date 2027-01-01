package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// captureInput, metin yazılan bir giriş açıksa (süzgeç) onu verir; bu sırada genel
// tuşlar (q, 1-7...) devre dışıdır.
func (m Model) captureInput() *input {
	switch {
	case m.tab == tabProviders && m.prov.filtering:
		return m.prov.filter
	case m.tab == tabRequests && m.rq.filtering:
		return m.rq.filter
	}
	return nil
}

func (m Model) onKey(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	k := keyName(msg)
	if k == "ctrl+c" {
		if m.dlg != nil && m.dlg.quitGuard {
			m.quitting = true
			return m, tea.Quit
		}
		return m.tryQuit()
	}
	if m.dlg != nil {
		return m.dialogKey(msg)
	}
	if m.captureInput() != nil {
		return m.tabKey(msg)
	}
	switch k {
	case "q":
		return m.tryQuit()
	case "1", "2", "3", "4", "5", "6", "7":
		return m.gotoTab(tab(k[0] - '1'))
	case "tab":
		return m.gotoTab((m.tab + 1) % numTabs)
	case "shift+tab":
		return m.gotoTab((m.tab + numTabs - 1) % numTabs)
	case "?":
		m.dlg = m.helpDialog()
		return m, nil
	case "r":
		if m.tab == tabQuota {
			return m.quotaPoll()
		}
		return m.refresh()
	}
	return m.tabKey(msg)
}

func (m Model) tabKey(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	switch m.tab {
	case tabDash:
		return m.dashKey(msg)
	case tabKeys:
		return m.keysKey(msg)
	case tabProviders:
		return m.provKey(msg)
	case tabRouting:
		return m.routingKey(msg)
	case tabRequests:
		return m.reqKey(msg)
	case tabSettings:
		return m.setKey(msg)
	case tabQuota:
		return m.quotaKey(msg)
	}
	return m, nil
}

// gotoTab, sekme değiştirir; kaydedilmemiş yönlendirme taslağı varsa önce sorar.
func (m Model) gotoTab(t tab) (Model, tea.Cmd) {
	if t == m.tab {
		return m, nil
	}
	if m.tab == tabRouting && m.routingDirty() {
		m.dlg = m.leaveDialog(func(m Model) Model { m.tab = t; return m }, false)
		return m, nil
	}
	m.tab = t
	m.prov.filtering, m.rq.filtering = false, false
	return m.refresh()
}

func (m Model) tryQuit() (Model, tea.Cmd) {
	if m.routingDirty() {
		m.dlg = m.leaveDialog(nil, true)
		return m, nil
	}
	m.quitting = true
	return m, tea.Quit
}

// leaveDialog, kaydedilmemiş yönlendirme taslağı varken sekmeden/uygulamadan çıkarken sorulur.
func (m Model) leaveDialog(proceed func(Model) Model, quit bool) *dialog {
	d := &dialog{title: m.T("tui_tab_routing"), quitGuard: true, body: []string{m.T("tui_rt_leave")}}
	d.choices = []choice{
		{key: "s", label: m.T("tui_save_leave"), fn: func(m Model) (Model, tea.Cmd) { return m.saveRoutesThen(proceed, quit) }},
		{key: "d", label: m.T("tui_discard_leave"), fn: func(m Model) (Model, tea.Cmd) {
			m.rt.draft, m.rt.hasDraft, m.rt.renames, m.rt.elsewhere = nil, false, nil, false
			if quit {
				m.quitting = true
				return m, tea.Quit
			}
			if proceed != nil {
				m = proceed(m)
			}
			m.prov.filtering, m.rq.filtering = false, false
			return m.refresh()
		}},
		{key: "n", label: m.T("tui_stay")},
	}
	return d
}

func (m Model) onWheel(msg tea.MouseWheelMsg) (Model, tea.Cmd) {
	d := 3
	switch msg.Button {
	case tea.MouseWheelUp:
		d = -3
	case tea.MouseWheelDown:
	default:
		return m, nil
	}
	if m.dlg != nil {
		if m.dlg.picker == nil && len(m.dlg.inputs) == 0 {
			m.dlg.scroll += d
			all, viewH := m.infoLines(m.dlg)
			m.dlg.scroll = clamp(m.dlg.scroll, 0, max(0, len(all)-viewH))
		}
		return m, nil
	}
	switch m.tab {
	case tabDash:
		m = m.dashWheel(d)
	case tabKeys:
		m.keys.l.scroll(d, len(m.people), m.keysRows())
	case tabProviders:
		if m.prov.focus == 1 {
			m.prov.ml.scroll(d, len(m.provModels()), m.provModelRows())
		} else {
			m.prov.l.scroll(d, len(m.provs), m.provRows())
			m.prov.ml = list{}
		}
	case tabRouting:
		if rs := m.curRoutes(); m.rt.focus == 1 && m.rt.sel.cur < len(rs) {
			m.rt.ml.scroll(d, len(rs[m.rt.sel.cur].models), m.routeRows())
		} else {
			m.rt.sel.scroll(d, len(rs), m.routeRows())
			m.rt.ml = list{}
		}
	case tabRequests:
		m.rq.l.scroll(d, len(m.rqView()), m.rqRows())
		if m.rqFollowing() {
			m = m.rqFlush()
		}
	case tabQuota:
		m = m.quotaScroll(d)
	}
	return m, nil
}

func (m Model) onClick(msg tea.MouseClickMsg) (Model, tea.Cmd) {
	if msg.Button != tea.MouseLeft || m.dlg != nil || m.tooSmall() {
		return m, nil
	}
	x, y := msg.X, msg.Y
	if y == 1 {
		for t, sp := range m.tabSpans() {
			if x >= sp[0] && x < sp[1] {
				return m.gotoTab(tab(t))
			}
		}
		return m, nil
	}
	y0 := y - hdrRows
	if y0 < 0 || y0 >= m.bodyH() {
		return m, nil
	}
	switch m.tab {
	case tabDash:
		lay := m.dashLayout()
		line := m.dash.off + (y0 - len(lay.pinTop))
		if row := line - lay.recentTop; y0 >= len(lay.pinTop) && row >= 0 && row < lay.nRecent {
			m.dash.cur = row
		}
	case tabKeys:
		if row := y0 - keysTop; row >= 0 {
			if idx := m.keys.l.off + row; idx < len(m.people) {
				m.keys.l.cur = idx
			}
		}
	case tabRequests:
		if row := y0 - reqTop; row >= 0 {
			if idx := m.rq.l.off + row; idx < len(m.rqView()) {
				m.rq.l.cur = idx
				if m.rqFollowing() {
					m = m.rqFlush()
				}
			}
		}
	case tabProviders:
		lw := m.provLeftW()
		if x < 1+lw {
			if idx := m.prov.l.off + y0 - 1; y0 >= 1 && idx < len(m.provs) {
				m.prov.l.cur, m.prov.focus, m.prov.ml = idx, 0, list{}
			}
		} else if pv, ok := m.selectedProvider(); ok {
			if row := y0 - (len(m.provDetail(pv, 1)) + 3); row >= 0 {
				if idx := m.prov.ml.off + row; idx < len(m.provModels()) {
					m.prov.ml.cur, m.prov.focus = idx, 1
				}
			}
		}
	case tabRouting:
		lw := m.routeLeftW()
		rs := m.curRoutes()
		if x < 1+lw {
			if idx := m.rt.sel.off + y0 - 3; y0 >= 3 && idx < len(rs) {
				m.rt.sel.cur, m.rt.focus, m.rt.ml = idx, 0, list{}
			}
		} else if m.rt.sel.cur < len(rs) {
			off := 3
			if rs[m.rt.sel.cur].prompt != "" {
				off++
			}
			if idx := m.rt.ml.off + y0 - off; y0 >= off && idx < len(rs[m.rt.sel.cur].models) {
				m.rt.ml.cur, m.rt.focus = idx, 1
			}
		}
	case tabSettings:
		if row := y0 - 2; row >= 0 && row < numSettings {
			m.set.l.cur = row
		}
	}
	return m, nil
}

// helpDialog, görünen sekmenin tüm tuşlarını listeler.
func (m Model) helpDialog() *dialog {
	g := []string{
		"1-7, Tab, Shift+Tab   " + m.T("tui_help_tabs"),
		"↑ ↓  j k  PgUp PgDn   " + m.T("tui_help_move"),
		"Enter                 " + m.T("tui_help_enter"),
		"Esc                   " + m.T("tui_help_esc"),
		"r                     " + m.T("tui_help_refresh"),
		"?                     " + m.T("tui_help_this"),
		"q, Ctrl+C             " + m.T("tui_h_quit"),
	}
	var t []string
	switch m.tab {
	case tabDash:
		t = []string{"m  " + m.T("tui_help_dash_m"), "↑ ↓  " + m.T("tui_h_request"), "Enter  " + m.T("tui_h_detail"), "PgUp PgDn Home End  " + m.T("tui_h_scroll")}
	case tabKeys:
		t = []string{"n  " + m.T("tui_help_keys_n"), "Space  " + m.T("tui_help_keys_space"), "g  " + m.T("tui_help_keys_g"),
			"x  " + m.T("tui_help_keys_x"), "d  " + m.T("tui_help_keys_d"), "M  " + m.T("tui_help_keys_M")}
	case tabProviders:
		t = []string{"Space  " + m.T("tui_help_prov_space"), "k  " + m.T("tui_help_prov_k"), "K  " + m.T("tui_help_prov_K"),
			"t  " + m.T("tui_help_prov_t"), "f  " + m.T("tui_help_prov_f"), "Enter →  " + m.T("tui_help_prov_enter"),
			"Space (" + m.T("tui_models") + ")  " + m.T("tui_help_prov_model"), "a  " + m.T("tui_help_prov_a"), "p  " + m.T("tui_help_prov_p"),
			"b  " + m.T("tui_help_prov_b"), "o  " + m.T("tui_help_prov_o"), "N  " + m.T("tui_help_prov_autoadd"), "c (" + m.T("tui_models") + ")  " + m.T("tui_help_prov_c"), "C  " + m.T("tui_help_prov_C"),
			"z (" + m.T("tui_models") + ")  " + m.T("tui_help_prov_free"), "-  " + m.T("tui_help_prov_hide"), "H  " + m.T("tui_help_prov_H"), "u  " + m.T("tui_help_prov_unhide"), "x  " + m.T("tui_help_prov_purge"),
			"/  " + m.T("tui_h_filter"), "Esc ←  " + m.T("tui_h_back")}
	case tabRouting:
		t = []string{"t  " + m.T("tui_help_rt_t"), "s  " + m.T("tui_help_rt_s"), "u  " + m.T("tui_help_rt_u"),
			"n e d o  " + m.T("tui_help_rt_routes"),
			"F  " + m.T("tui_help_rt_free"), "f  " + m.T("tui_help_rt_f"), "b  " + m.T("tui_help_rt_b"), "Enter →  " + m.T("tui_h_models"),
			"Shift+↑↓  K J  " + m.T("tui_h_move"), "a  " + m.T("tui_help_rt_a"), "d  " + m.T("tui_h_remove"), "x  " + m.T("tui_help_rt_x"), "Esc ←  " + m.T("tui_h_back")}
	case tabRequests:
		t = []string{"Enter  " + m.T("tui_h_detail"), "e  " + m.T("tui_help_rq_e"), "/  " + m.T("tui_help_rq_filter"), "Home  " + m.T("tui_help_rq_home")}
	case tabSettings:
		t = []string{"Enter  " + m.T("tui_h_change")}
	case tabQuota:
		t = []string{"r  " + m.T("tui_help_quota_r"), "↑ ↓ PgUp PgDn Home End  " + m.T("tui_h_scroll")}
	}
	lines := []string{m.st.Bold(m.T("tui_help_tab_keys", m.T(tabKeysI18n[m.tab])))}
	lines = append(lines, t...)
	lines = append(lines, "", m.st.Bold(m.T("tui_help_global")))
	lines = append(lines, g...)
	lines = append(lines, "", m.st.Dim(m.TB("tui_help_scope")))
	return m.infoDialog(m.T("tui_h_help"), strings.Split(strings.Join(lines, "\n"), "\n"))
}
