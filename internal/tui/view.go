package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/tekinaltun/llm-router/internal/cli/chart"
)

// View, tea.Model arayüzüdür: alt ekran, fare tekerleği/tıklama.
func (m Model) View() tea.View {
	v := tea.NewView(m.Frame())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.WindowTitle = "Tekno LLM Router"
	return v
}

// Frame, ekranın tamamını (ANSI dizili) tek metin olarak verir.
func (m Model) Frame() string { return strings.Join(m.Lines(), "\n") }

// Lines, tam m.h satır verir; hiçbiri m.w hücreden geniş değildir.
func (m Model) Lines() []string {
	w, h := m.w, m.h
	if w <= 0 || h <= 0 {
		return []string{""}
	}
	var lines []string
	if m.tooSmall() {
		lines = m.smallLines()
	} else {
		lines = append(lines, m.titleBar(), m.tabBar())
		body := m.body()
		if m.dlg != nil {
			box, x, y := m.renderDialog()
			body = overlay(body, box, x, y, w)
		}
		lines = append(lines, body...)
		lines = append(lines, m.hintLine(), m.statusLine())
	}
	out := make([]string, h)
	for i := range out {
		if i < len(lines) {
			out[i] = fit(lines[i], w)
		}
	}
	return out
}

// smallLines, pencere en küçük boyuttan küçükse gösterilen uyarıdır.
func (m Model) smallLines() []string {
	msg := m.T("tui_too_small", m.w, m.h, minW, minH)
	var out []string
	if m.h >= 3 {
		out = append(out, "")
	}
	out = append(out, wrapText(m.st.Warn(msg), max(10, m.w-2))...)
	out = append(out, m.st.Dim(m.T("tui_too_small_hint")))
	return out
}

func (m Model) titleBar() string {
	left := " " + m.st.AccentBold("Tekno LLM Router") + " " + m.st.Dim("v"+strings.TrimPrefix(m.opt.Version, "v"))
	ind := m.st.Good("●") + " " + m.T("tui_connected")
	switch {
	case m.sessionLost:
		ind = m.st.Bad("●") + " " + m.T("tui_session_lost_short")
	case !m.connected:
		ind = m.st.Warn("●") + " " + m.T("tui_reconnecting")
	}
	right := ind + "  " + m.st.Dim(m.opt.BaseURL) + " "
	gap := m.w - dw(left) - dw(right)
	if gap < 1 {
		right = ind + " "
		gap = m.w - dw(left) - dw(right)
	}
	if gap < 1 {
		return left
	}
	return left + strings.Repeat(" ", gap) + right
}

// tabText, sekme düğmesinin sağ boşluksuz metnidir.
func (m Model) tabText(t tab) string {
	s := " " + itoa(int(t)+1) + " " + m.T(tabKeysI18n[t])
	if t == tabRouting && m.routingDirty() {
		s += "*"
	}
	return s
}

// tabLabel, sekme düğmesinin metnidir; hepsi sığmıyorsa sağ boşluklar atılır.
func (m Model) tabLabel(t tab) string {
	total := int(numTabs)
	for i := tab(0); i < numTabs; i++ {
		total += dw(m.tabText(i))
	}
	if total > m.w {
		return m.tabText(t)
	}
	return m.tabText(t) + " "
}

// tabSpans, sekme düğmelerinin [başlangıç, bitiş) sütunlarıdır (tıklama için).
func (m Model) tabSpans() [numTabs][2]int {
	var sp [numTabs][2]int
	x := 0
	for t := tab(0); t < numTabs; t++ {
		wd := dw(m.tabLabel(t))
		sp[t] = [2]int{x, x + wd}
		x += wd
	}
	return sp
}

func (m Model) tabBar() string {
	var b strings.Builder
	for t := tab(0); t < numTabs; t++ {
		l := m.tabLabel(t)
		if t == m.tab {
			b.WriteString(m.st.Rev(m.st.Bold(l)))
		} else {
			b.WriteString(l)
		}
	}
	return b.String()
}

func (m Model) hintLine() string {
	if m.dlg != nil {
		return " " + m.st.Dim(m.T("tui_hint_dialog"))
	}
	// Genel tuşlar (yardım, çıkış) hep görünür kalır; sekme ipuçları sığdığı kadar.
	global := "? " + m.T("tui_h_help") + " · q " + m.T("tui_h_quit")
	// sığmayan ipuçları sondan tek tek atılır (yarım ipucu gösterilmez)
	items := strings.Split(m.tabHints(), " · ")
	room := m.w - 2 - dw(global) - 3
	for len(items) > 0 && dw(strings.Join(items, " · ")) > room {
		items = items[:len(items)-1]
	}
	tabPart := strings.Join(items, " · ")
	if tabPart == "" {
		return " " + m.st.Dim(global)
	}
	return " " + m.st.Dim(tabPart+" · "+global)
}

func (m Model) statusLine() string {
	if m.sessionLost {
		return " " + m.st.Bad(m.T("tui_session_lost"))
	}
	f := m.fl
	if f.text == "" {
		return ""
	}
	switch f.kind {
	case "ok":
		return " " + m.st.Good("✓ "+f.text)
	case "warn":
		return " " + m.st.Warn("! "+f.text)
	}
	return " " + m.st.Bad("✗ "+f.text)
}

// body, görünen sekmenin tam bodyH satırını verir.
func (m Model) body() []string {
	var ls []string
	switch m.tab {
	case tabDash:
		ls = m.dashBody()
	case tabKeys:
		ls = m.keysBody()
	case tabProviders:
		ls = m.provBody()
	case tabRouting:
		ls = m.routingBody()
	case tabRequests:
		ls = m.reqBody()
	case tabSettings:
		ls = m.settingsBody()
	case tabQuota:
		ls = m.quotaBody()
	}
	n := m.bodyH()
	for len(ls) < n {
		ls = append(ls, "")
	}
	return ls[:n]
}

// tabHints, sekmeye özgü ipucu satırıdır (genel tuşlar sona eklenir).
func (m Model) tabHints() string {
	var parts []string
	switch m.tab {
	case tabDash:
		parts = []string{"↑↓ " + m.T("tui_h_request"), "Enter " + m.T("tui_h_detail"), "m " + m.T("tui_h_metric"), "PgUp/PgDn " + m.T("tui_h_scroll")}
	case tabKeys:
		parts = []string{"n " + m.T("tui_h_new"), "Space " + m.T("tui_h_pause"), "g " + m.T("tui_h_reveal"), "x " + m.T("tui_h_reset"), "d " + m.T("tui_h_delete"), "M master"}
	case tabProviders:
		switch {
		case m.prov.focus == 1 && m.prov.showHidden:
			parts = []string{"u/Enter " + m.T("tui_h_unhide"), "x " + m.T("tui_h_purge"), "H " + m.T("tui_h_visible"), "/ " + m.T("tui_h_filter"), "←/Esc " + m.T("tui_h_back")}
		case m.prov.focus == 1:
			parts = []string{"Space " + m.T("tui_h_model_toggle"), "- " + m.T("tui_h_hide"), "z " + m.T("tui_h_free"), "w " + m.T("tui_h_context"), "a " + m.T("tui_h_addmodel"), "H " + m.T("tui_h_hidden"), "/ " + m.T("tui_h_filter"), "←/Esc " + m.T("tui_h_back")}
		default:
			// dar terminalde sondakiler atılır: yeni/az bilinen tuşlar öne alındı
			parts = []string{"Space " + m.T("tui_h_on_off"), "a " + m.T("tui_h_addmodel"), "p " + m.T("tui_h_plan"), "H " + m.T("tui_h_hidden"), "k " + m.T("tui_h_setkey"), "K " + m.T("tui_h_delkey"), "t " + m.T("tui_h_test"), "f " + m.T("tui_h_discover"), "b " + m.T("tui_h_billing"), "o " + m.T("tui_h_header"), "N " + m.T("tui_h_autoadd"), "→ " + m.T("tui_h_models")}
		}
		if m.prov.focus == 1 && len(m.parked("")) > 0 {
			parts = append([]string{"c " + m.T("tui_h_unpark"), "C " + m.T("tui_h_unpark_all")}, parts...)
		} else if len(m.parked("")) > 0 {
			parts = append([]string{"C " + m.T("tui_h_unpark_all")}, parts...)
		}
	case tabRouting:
		parts = m.routingHints()
	case tabRequests:
		parts = []string{"Enter " + m.T("tui_h_detail"), "e " + m.T("tui_h_errors"), "/ " + m.T("tui_h_filter"), "Home " + m.T("tui_h_newest")}
	case tabSettings:
		parts = []string{"Enter " + m.T("tui_h_change")}
	case tabQuota:
		parts = []string{"r " + m.T("tui_h_quota_poll"), "↑↓ PgUp/PgDn " + m.T("tui_h_scroll")}
	}
	return strings.Join(parts, " · ")
}

// --- ortak çizim parçaları -----------------------------------------------------

// header, bölüm başlığı çizgisidir.
func (m Model) sectionTitle(t string) string { return m.st.AccentBold(t) }

// selectRow, seçili satırı ters renkle işaretler (renksiz terminalde de görünür).
func (m Model) selectRow(line string, w int) string {
	return m.st.Rev(pad("▸ "+plain(line), w))
}

func (m Model) plainRow(line string) string { return "  " + line }

// tableLines, chart.Table ile tablo çizer; sütun genişlikleri tüm satırlardan hesaplanır.
func (m Model) tableLines(headers []string, rows [][]string, aligns []chart.Align, w int) []string {
	t := chart.Table{Headers: headers, Rows: rows, Aligns: aligns, MaxWidth: w, Style: m.st.chart()}
	return t.Render()
}
