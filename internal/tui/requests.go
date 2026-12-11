package tui

import (
	"fmt"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/tekinaltun/llm-router/internal/cli"
	"github.com/tekinaltun/llm-router/internal/cli/chart"
)

const (
	reqFetchLimit = 300 // listede tutulan en çok kayıt
	reqTop        = 3   // gövdede ilk veri satırı (bilgi + başlık + ayraç)
)

// reqUI, istekler sekmesinin durumudur.
type reqUI struct {
	l          list
	errorsOnly bool
	q          string
	filter     *input
	filtering  bool
	pending    []cli.RequestRecord // imleç aşağıdayken gelen yeni istekler (eskiden yeniye)
}

func (m Model) rqRows() int { return max(1, m.bodyH()-reqTop) }

// rqView, süzgeçlere uyan istekleri verir (yeniden eskiye).
func (m Model) rqView() []cli.RequestRecord {
	if !m.rq.errorsOnly && m.rq.q == "" {
		return m.reqs
	}
	q := strings.ToLower(m.rq.q)
	var out []cli.RequestRecord
	for _, r := range m.reqs {
		if m.rq.errorsOnly && r.Status == "ok" {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(r.Model+" "+r.PersonName), q) {
			continue
		}
		out = append(out, r)
	}
	return out
}

func (m Model) matchesRq(r cli.RequestRecord) bool {
	if m.rq.errorsOnly && r.Status == "ok" {
		return false
	}
	q := strings.ToLower(m.rq.q)
	return q == "" || strings.Contains(strings.ToLower(r.Model+" "+r.PersonName), q)
}

func (m Model) rqFollowing() bool { return m.rq.l.cur == 0 && m.rq.l.off == 0 }

func (m Model) hasRecord(id string) bool {
	for _, r := range m.reqs {
		if r.ID == id {
			return true
		}
	}
	for _, r := range m.rq.pending {
		if r.ID == id {
			return true
		}
	}
	return false
}

// rqLive, canlı gelen isteği işler: imleç ilk satırdaysa listenin başına eklenir,
// aşağıdaysa liste kıpırdamaz ve "duraklatıldı, N yeni" işareti artar.
func (m Model) rqLive(rec cli.RequestRecord) Model {
	if m.hasRecord(rec.ID) {
		return m
	}
	if m.rqFollowing() {
		m.reqs = append([]cli.RequestRecord{rec}, m.reqs...)
		if len(m.reqs) > reqFetchLimit {
			m.reqs = m.reqs[:reqFetchLimit]
		}
		m.hasReq = true
		return m
	}
	m.rq.pending = append(m.rq.pending, rec)
	return m
}

// rqFlush, bekleyen yeni istekleri listenin başına katar.
func (m Model) rqFlush() Model {
	if len(m.rq.pending) == 0 {
		return m
	}
	merged := make([]cli.RequestRecord, 0, len(m.reqs)+len(m.rq.pending))
	for i := len(m.rq.pending) - 1; i >= 0; i-- {
		merged = append(merged, m.rq.pending[i])
	}
	merged = append(merged, m.reqs...)
	if len(merged) > reqFetchLimit {
		merged = merged[:reqFetchLimit]
	}
	m.reqs, m.rq.pending = merged, nil
	return m
}

func (m Model) rqPendingShown() int {
	n := 0
	for _, r := range m.rq.pending {
		if m.matchesRq(r) {
			n++
		}
	}
	return n
}

func (m Model) reqBody() []string {
	if !m.hasReq {
		return []string{" " + m.st.Dim(m.T("tui_loading"))}
	}
	view := m.rqView()
	// bilgi satırı
	var info []string
	info = append(info, m.T("tui_n_records", len(view)))
	if m.rq.errorsOnly {
		info = append(info, m.st.Warn(m.T("tui_only_errors")))
	}
	if m.rq.filtering {
		info = append(info, m.T("tui_filter")+": "+m.rq.filter.render(24, true, m.st))
	} else if m.rq.q != "" {
		info = append(info, m.T("tui_filter")+": "+m.rq.q)
	}
	l0 := " " + m.st.Dim(strings.Join(info[:1], ""))
	if len(info) > 1 {
		l0 += m.st.Dim(" · ") + strings.Join(info[1:], m.st.Dim(" · "))
	}
	if n := m.rqPendingShown(); n > 0 {
		l0 += "  " + m.st.Warn("⏸ "+m.T("tui_paused_new", n))
	}
	out := []string{l0}
	if len(view) == 0 {
		return append(out, " "+m.st.Dim(m.T("requests_none")))
	}
	var rows [][]string
	for _, q := range view {
		rows = append(rows, []string{m.fmtTS(q.TS), nz(q.PersonName), q.Model, q.Task, m.statusCell(q),
			chart.Tokens(q.Usage.Total()), chart.USD(q.Cost.Total), chart.DurationMS(q.DurationMS)})
	}
	tl := m.tableLines([]string{m.T("col_time"), m.T("col_key"), m.T("col_model"), m.T("col_task"), m.T("col_status"),
		m.T("col_tokens"), m.T("col_cost"), m.T("col_duration")}, rows,
		[]chart.Align{chart.Left, chart.Left, chart.Left, chart.Left, chart.Left, chart.Right, chart.Right, chart.Right}, m.w-4)
	out = append(out, " "+"  "+tl[0], " "+"  "+tl[1])
	lo, hi := m.rq.l.window(len(view), m.rqRows())
	for i := lo; i < hi; i++ {
		if i == m.rq.l.cur {
			out = append(out, " "+m.selectRow(tl[2+i], m.w-2))
		} else {
			out = append(out, " "+m.plainRow(tl[2+i]))
		}
	}
	return out
}

func (m Model) reqKey(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	k := keyName(msg)
	if m.rq.filtering {
		switch k {
		case "enter":
			m.rq.filtering = false
		case "esc":
			m.rq.filtering, m.rq.q = false, ""
			m.rq.filter.set("")
			m.rq.l = list{}
			m = m.rqFlush()
		default:
			if m.rq.filter.handle(msg) {
				m.rq.q = m.rq.filter.value()
				m.rq.l = list{}
				m = m.rqFlush()
			}
		}
		return m, nil
	}
	view := m.rqView()
	rows := m.rqRows()
	n := len(view)
	switch k {
	case "up", "k":
		m.rq.l.move(-1, n, rows)
	case "down", "j":
		m.rq.l.move(1, n, rows)
	case "pgup":
		m.rq.l.move(-rows, n, rows)
	case "pgdown":
		m.rq.l.move(rows, n, rows)
	case "home", "g":
		m.rq.l.move(-n, n, rows)
	case "end", "G":
		m.rq.l.move(n, n, rows)
	case "e":
		m.rq.errorsOnly = !m.rq.errorsOnly
		m.rq.l = list{}
		m = m.rqFlush()
	case "/":
		m.rq.filtering = true
	case "esc":
		if m.rq.q != "" {
			m.rq.q = ""
			m.rq.filter.set("")
			m.rq.l = list{}
			m = m.rqFlush()
		}
	case "enter":
		if m.rq.l.cur < n {
			return m, m.openRequest(view[m.rq.l.cur].ID)
		}
	}
	if m.rqFollowing() {
		m = m.rqFlush()
	}
	m.rq.l.fix(len(m.rqView()), rows)
	return m, nil
}

// requestDialog, istek ayrıntısını (alanlar + deneme listesi) pencerede gösterir.
func (m Model) requestDialog(d cli.RequestDetail) *dialog {
	q := d.Request
	kv := func(k, v string) string { return m.st.Dim(chart.Pad(m.T(k), 12, chart.Left)) + " " + v }
	model := q.Model
	if !strings.HasPrefix(q.Model, q.Provider+"/") {
		model = q.Provider + "/" + q.Model
	}
	if q.UpstreamModel != "" && q.UpstreamModel != q.Model {
		model += " → " + q.UpstreamModel
	}
	rule := nz(q.Rule)
	if q.Reason != "" {
		rule += " — " + q.Reason
	}
	cost := chart.USD(q.Cost.Total)
	if q.Cost.Estimated {
		cost += " (" + m.T("estimated") + ")"
	}
	var flags []string
	if q.Stream {
		flags = append(flags, "stream")
	}
	if q.CacheHit {
		flags = append(flags, "cache-hit")
	}
	if q.Manual {
		flags = append(flags, "manual")
	}
	sort.Strings(flags)
	lines := []string{
		kv("lbl_id", q.ID),
		kv("lbl_time", q.TS.Local().Format("2006-01-02 15:04:05")),
		kv("lbl_key", nz(q.PersonName)),
		kv("lbl_source", nz(q.Source)+" · "+nz(q.InboundFormat)),
		kv("lbl_task", fmt.Sprintf("%s / %s / %s", nz(q.Task), nz(q.Tier), nz(q.Effort))),
		kv("lbl_rule", rule),
		kv("lbl_model", model),
		kv("lbl_status", m.statusCell(q)),
		kv("lbl_tokens", fmt.Sprintf("%s in · %s out · %s cache-w · %s cache-r", chart.Tokens(q.Usage.InputTokens),
			chart.Tokens(q.Usage.OutputTokens), chart.Tokens(q.Usage.CacheWriteTokens), chart.Tokens(q.Usage.CacheReadTokens))),
		kv("lbl_cost", cost),
		kv("lbl_duration", chart.DurationMS(q.DurationMS)),
	}
	if len(flags) > 0 {
		lines = append(lines, kv("lbl_flags", strings.Join(flags, ", ")))
	}
	if q.Error != "" {
		lines = append(lines, "", m.st.Bad(m.T("lbl_error")+": "+q.Error))
	}
	if len(d.Attempts) > 0 {
		lines = append(lines, "", m.st.Bold(m.T("attempts")))
		for i, a := range d.Attempts {
			res := m.st.Good("ok")
			if !a.OK {
				res = m.st.Bad(nz(a.ErrorClass))
			}
			lines = append(lines, fmt.Sprintf("%d. %s/%s  %s  HTTP %d  %s", i+1, a.Provider, a.Model, res, a.HTTPStatus, chart.DurationMS(a.DurationMS)))
			if a.Error != "" {
				lines = append(lines, "   "+m.st.Dim(a.Error))
			}
		}
	}
	return m.infoDialog(m.T("tui_request_title"), lines)
}
