package tui

import (
	"context"
	"errors"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/tekinaltun/llm-router/internal/cli"
	"github.com/tekinaltun/llm-router/internal/cli/chart"
	"github.com/tekinaltun/llm-router/internal/quota"
)

// quotaUI, kota sekmesinin durumudur.
type quotaUI struct {
	rep    cli.QuotaReport
	has    bool
	noData bool // sunucu eski: kota bildirmiyor
	busy   bool // "şimdi denetle" sürüyor
	off    int
}

type quotaMsg struct {
	v      cli.QuotaReport
	err    error
	forced bool
}

// quotaPoll, sunucudan bütün sağlayıcıları şimdi sorgulamasını ister.
func (m Model) quotaPoll() (Model, tea.Cmd) {
	if m.quota.busy {
		return m, nil
	}
	m.quota.busy = true
	api := m.api
	return m, m.call(rpcTimeout, func(ctx context.Context) tea.Msg {
		v, err := api.Quotas(ctx, true)
		return quotaMsg{v: v, err: err, forced: true}
	})
}

func (m Model) onQuota(msg quotaMsg) (Model, tea.Cmd) {
	switch {
	case errors.Is(msg.err, cli.ErrNoQuota):
		m.quota.noData, msg.err = true, nil
	case msg.err == nil:
		m.quota.rep, m.quota.has, m.quota.noData = msg.v, true, false
	}
	m = m.quotaScroll(0)
	if !msg.forced {
		return m.dataDone(msg.err)
	}
	// "Şimdi denetle" uzun sürebilir: uçuş sayacına girmez, öbür sekmelerin
	// yenilemesini bekletmez.
	m.quota.busy = false
	if msg.err != nil {
		return m.onErr(msg.err, true)
	}
	if !m.sessionLost {
		m.connected = true
	}
	return m, nil
}

// quotaScroll, görünümü d satır kaydırır (0: yalnız sınırlar içinde tutar).
func (m Model) quotaScroll(d int) Model {
	m.quota.off = clamp(m.quota.off+d, 0, max(0, len(m.quotaLines())-m.bodyH()))
	return m
}

func (m Model) quotaKey(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	page := max(1, m.bodyH()-1)
	switch keyName(msg) {
	case "up", "k":
		m = m.quotaScroll(-1)
	case "down", "j":
		m = m.quotaScroll(1)
	case "pgup":
		m = m.quotaScroll(-page)
	case "pgdown":
		m = m.quotaScroll(page)
	case "home":
		m = m.quotaScroll(-m.quota.off)
	case "end":
		m = m.quotaScroll(1 << 20)
	}
	return m, nil
}

func (m Model) quotaBody() []string {
	ls := m.quotaLines()
	return ls[clamp(m.quota.off, 0, max(0, len(ls)-m.bodyH())):]
}

func (m Model) quotaColor(s quota.State, text string) string {
	switch s {
	case quota.Empty:
		return m.st.Bad(text)
	case quota.Low:
		return m.st.Warn(text)
	case quota.OK:
		return m.st.Good(text)
	}
	return text
}

// quotaLines, sekmenin kaydırılabilir bütün satırlarıdır.
func (m Model) quotaLines() []string {
	q := m.quota
	if q.noData {
		return append([]string{""}, wrapText(" "+m.st.Warn(m.T("quota_unsupported_server")), m.w-2)...)
	}
	if !q.has {
		return []string{" " + m.st.Dim(m.T("tui_loading"))}
	}
	head := cli.QuotaIntervalText(m.tr, q.rep.Auto.IntervalMinutes)
	if t := cli.QuotaTime(q.rep.Auto.LastRun); !t.IsZero() {
		head += " · " + m.T("quota_last_run", m.fmtTS(t))
	}
	if q.busy {
		head += " · " + m.T("tui_quota_busy")
	}
	out := []string{" " + m.st.Dim(head)}
	if len(q.rep.Providers) == 0 {
		return append(out, " "+m.st.Dim(m.T("quota_none")))
	}
	for _, p := range q.rep.Providers {
		if cli.QuotaWorst(p) == quota.Empty {
			out = append(out, " "+m.st.Dim(m.T("quota_moved")))
			break
		}
	}
	providers := append([]cli.ProviderQuota(nil), q.rep.Providers...)
	sort.SliceStable(providers, func(i, j int) bool {
		return strings.ToLower(providers[i].Name) < strings.ToLower(providers[j].Name)
	})
	for _, p := range providers {
		name := p.Name
		if name == "" {
			name = p.ID
		}
		info := m.T("tui_quota_free", cli.QuotaFree(p))
		if t := cli.QuotaTime(p.FetchedAt); !t.IsZero() {
			info += " · " + m.T("quota_last_run", m.fmtTS(t))
		}
		out = append(out, "", " "+m.sectionTitle(chart.Truncate(name, m.w-2)),
			"   "+m.quotaColor(cli.QuotaWorst(p), cli.QuotaStates(m.tr, p)), "   "+m.st.Dim(info))
		if note := cli.QuotaNote(m.tr, p); note != "" {
			// Giriş komutu kopyalanabilsin diye kendi satırında başlar.
			note = strings.Replace(note, ": bl auth login", ":\nbl auth login", 1)
			for _, l := range wrapText(note, m.w-4) {
				out = append(out, "   "+m.st.Dim(l))
			}
		}
		if len(p.Windows) == 0 {
			continue
		}
		var rows [][]string
		for _, w := range p.Windows {
			wn, scope, left, used := cli.QuotaWindowCells(m.tr, w)
			reset := "-"
			if w.ResetsAt != nil {
				reset = m.fmtTS(*w.ResetsAt)
			}
			rows = append(rows, []string{wn, scope, left, used, reset})
		}
		for _, l := range m.tableLines([]string{m.T("col_window"), m.T("col_class"), m.T("col_left"), m.T("col_used"), m.T("col_resets")}, rows,
			[]chart.Align{chart.Left, chart.Left, chart.Right, chart.Right, chart.Left}, m.w-5) {
			out = append(out, "   "+l)
		}
	}
	return out
}
