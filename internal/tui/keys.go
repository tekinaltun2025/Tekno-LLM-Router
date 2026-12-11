package tui

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/tekinaltun/llm-router/internal/cli"
	"github.com/tekinaltun/llm-router/internal/cli/chart"
)

// keysUI, anahtarlar sekmesinin durumudur.
type keysUI struct{ l list }

const keysTop = 3 // gövdede ilk veri satırının dizini (özet + başlık + ayraç)

func (m Model) keysRows() int { return max(1, m.bodyH()-keysTop) }

func (m Model) selectedPerson() (cli.Person, bool) {
	if m.keys.l.cur < 0 || m.keys.l.cur >= len(m.people) {
		return cli.Person{}, false
	}
	return m.people[m.keys.l.cur], true
}

func (m Model) personState(p cli.Person) string {
	switch {
	case p.Disabled:
		return m.st.Warn(m.T("state_paused"))
	case m.hasTime(p.ExpiresAt) && p.ExpiresAt.Before(m.now()):
		return m.st.Bad(m.T("expired"))
	}
	return m.st.Good(m.T("state_active"))
}

func (m Model) keysBody() []string {
	if !m.hasPpl {
		return []string{" " + m.st.Dim(m.T("tui_loading"))}
	}
	if len(m.people) == 0 {
		return []string{" " + m.st.Dim(m.T("keys_none"))}
	}
	active, paused := 0, 0
	for _, p := range m.people {
		if p.Disabled {
			paused++
		} else {
			active++
		}
	}
	out := []string{" " + m.st.Dim(m.T("tui_keys_summary", len(m.people), active, paused))}
	var rows [][]string
	for _, p := range m.people {
		name := p.Name
		if p.ID == "master" {
			name += " [master]"
		}
		hint := "-"
		if p.KeyPrefix != "" {
			hint = p.KeyPrefix + "…"
		}
		rows = append(rows, []string{name, m.personState(p), chart.Count(p.Usage.RequestsDay), chart.Count(p.Usage.RequestsMonth),
			chart.Tokens(p.Usage.TokensMonth), hint, m.fmtTS(p.LastUsed)})
	}
	tl := m.tableLines([]string{m.T("col_name"), m.T("col_state"), m.T("col_req_day"), m.T("col_req_month"), m.T("col_tok_month"),
		m.T("col_key"), m.T("col_last_used")}, rows,
		[]chart.Align{chart.Left, chart.Left, chart.Right, chart.Right, chart.Right, chart.Left, chart.Left}, m.w-4)
	out = append(out, " "+"  "+tl[0], " "+"  "+tl[1])
	lo, hi := m.keys.l.window(len(rows), m.keysRows())
	for i := lo; i < hi; i++ {
		l := tl[2+i]
		if i == m.keys.l.cur {
			out = append(out, " "+m.selectRow(l, m.w-2))
		} else {
			out = append(out, " "+m.plainRow(l))
		}
	}
	return out
}

// keyDialog, yeni/açılan anahtar metnini gösteren penceredir; kapanınca metin silinir.
func (m Model) keyDialog(title, note, key string) *dialog {
	lines := []string{}
	if note != "" {
		lines = append(lines, m.st.Dim(note), "")
	}
	lines = append(lines, m.st.Bold(key))
	return m.infoDialog(title, lines, choice{key: "c", label: m.T("tui_copy"), keep: true, fn: func(m Model) (Model, tea.Cmd) {
		m2, cmd := m.say("ok", m.T("tui_copied"))
		return m2, tea.Batch(tea.SetClipboard(key), cmd)
	}})
}

func (m Model) newKeyName() string {
	used := map[string]bool{}
	for _, p := range m.people {
		used[p.Name] = true
	}
	n := 1
	for used[fmt.Sprintf("API %d", n)] {
		n++
	}
	return fmt.Sprintf("API %d", n)
}

func (m Model) keysKey(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	rows := m.keysRows()
	n := len(m.people)
	api := m.api
	switch k := keyName(msg); k {
	case "up", "k":
		m.keys.l.move(-1, n, rows)
	case "down", "j":
		m.keys.l.move(1, n, rows)
	case "pgup":
		m.keys.l.move(-rows, n, rows)
	case "pgdown":
		m.keys.l.move(rows, n, rows)
	case "home":
		m.keys.l.move(-n, n, rows)
	case "end":
		m.keys.l.move(n, n, rows)
	case "n":
		m.dlg = m.formDialog(m.T("tui_key_new"), m.T("tui_key_new_note"), []string{m.T("tui_key_name")}, nil,
			nil, func(m Model, v []string) (Model, tea.Cmd) {
				name := strings.TrimSpace(v[0])
				if name == "" {
					return m.say("bad", m.T("tui_key_name_required"))
				}
				return m, m.act(func(ctx context.Context) actMsg {
					r, err := api.CreatePerson(ctx, name)
					if err != nil {
						return actMsg{err: err}
					}
					return actMsg{ok: m.T("tui_key_created", name), reload: true,
						dlg: m.keyDialog(m.T("tui_key_new")+": "+name, m.T("tui_key_shown_once"), r.APIKey)}
				})
			})
		m.dlg.inputs[0].max = 64
		m.dlg.inputs[0].ph = m.newKeyName() // varsayılan ad: soluk yer tutucu, yazınca silinir
	case "space", "g", "x", "d":
		p, ok := m.selectedPerson()
		if !ok {
			return m, nil
		}
		return m.keyAction(k, p)
	case "M":
		return m, m.act(func(ctx context.Context) actMsg {
			key, _, err := api.MasterKey(ctx, false)
			if err != nil {
				return actMsg{err: err}
			}
			return actMsg{dlg: m.masterDialog(key)}
		})
	}
	return m, nil
}

func (m Model) masterDialog(key string) *dialog {
	api := m.api
	d := m.keyDialog(m.T("tui_master_title"), m.T("tui_master_note"), key)
	d.choices = append(d.choices, choice{key: "r", label: m.T("tui_h_reset"), fn: func(m Model) (Model, tea.Cmd) {
		m.dlg = m.confirmDialog(m.T("tui_master_title"), m.T("confirm_master_reset"), func(m Model) (Model, tea.Cmd) {
			return m, m.act(func(ctx context.Context) actMsg {
				nk, _, err := api.MasterKey(ctx, true)
				if err != nil {
					return actMsg{err: err}
				}
				return actMsg{ok: m.T("tui_master_reset_done"), reload: true, dlg: m.masterDialog(nk)}
			})
		})
		return m, nil
	}})
	return d
}

func (m Model) keyAction(k string, p cli.Person) (Model, tea.Cmd) {
	api := m.api
	id, name := p.ID, p.Name
	switch k {
	case "space":
		return m, m.act(func(ctx context.Context) actMsg {
			warn, err := api.SetPersonEnabled(ctx, id, p.Disabled)
			if err != nil {
				return actMsg{err: err}
			}
			if warn != "" {
				return actMsg{warn: warn, reload: true}
			}
			if p.Disabled {
				return actMsg{ok: m.T("key_resumed", name), reload: true}
			}
			return actMsg{ok: m.T("key_paused", name), reload: true}
		})
	case "g":
		return m, m.act(func(ctx context.Context) actMsg {
			key, err := api.RevealPersonKey(ctx, id)
			if err != nil {
				return actMsg{err: err}
			}
			return actMsg{dlg: m.keyDialog(name, m.T("tui_key_reveal_note"), key)}
		})
	case "x":
		m.dlg = m.confirmDialog(name, m.T("confirm_key_reset", name), func(m Model) (Model, tea.Cmd) {
			return m, m.act(func(ctx context.Context) actMsg {
				key, err := api.ResetPersonKey(ctx, id)
				if err != nil {
					return actMsg{err: err}
				}
				return actMsg{ok: m.T("key_reset", name), reload: true, dlg: m.keyDialog(name, m.T("tui_key_shown_once"), key)}
			})
		})
	case "d":
		m.dlg = m.confirmDialog(name, m.T("confirm_key_delete", name), func(m Model) (Model, tea.Cmd) {
			return m, m.act(func(ctx context.Context) actMsg {
				warn, err := api.DeletePerson(ctx, id)
				if err != nil {
					return actMsg{err: err}
				}
				if warn != "" {
					return actMsg{warn: warn, reload: true}
				}
				return actMsg{ok: m.T("key_deleted", name), reload: true}
			})
		})
	}
	return m, nil
}
