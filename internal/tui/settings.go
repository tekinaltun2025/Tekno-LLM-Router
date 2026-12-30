package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/tekinaltun/llm-router/internal/cli"
	"github.com/tekinaltun/llm-router/internal/cli/chart"
	"github.com/tekinaltun/llm-router/internal/edition"
)

// setUI, ayarlar sekmesinin durumudur.
type setUI struct{ l list }

const (
	setLang = iota
	setQuality
	setSharing
	setPassword
	setBackup
	setImport
	setRestore
	numSettings
)

func (m Model) loginMethodText() string {
	switch m.opt.LoginMethod {
	case "cache":
		return m.T("tui_login_cache")
	case "token":
		return m.T("tui_login_token")
	case "env":
		return m.T("tui_login_env")
	case "prompt":
		return m.T("tui_login_prompt")
	}
	return nz(m.opt.LoginMethod)
}

func (m Model) sharingText() string {
	if !m.hasSet || m.share.Mode == "" || m.share.Mode == "off" {
		return m.T("sharing_off")
	}
	st := m.T("sharing_closed")
	if m.share.Open {
		st = m.st.Warn(m.T("sharing_open"))
	}
	return m.share.Mode + " (" + st + ") · " + m.T("tui_active_keys", m.share.ActivePeople)
}

// sharingHint: paylaşım açıksa kapatma ipucu, kapalıysa tarayıcıya yönlendirme.
func (m Model) sharingHint() string {
	if !m.hasSet || m.share.Mode == "" || m.share.Mode == "off" {
		return m.TB("tui_set_sharing_browser")
	}
	return m.T("tui_set_sharing_hint")
}

// tailPath, uzun yolu başı "…" ile keserek sonunu korur (dosya adı görünür kalsın).
func tailPath(p string, w int) string {
	r := []rune(p)
	if w < 2 || len(r) <= w {
		return p
	}
	return "…" + string(r[len(r)-(w-1):])
}

func (m Model) settingsBody() []string {
	langName := "Türkçe (tr)"
	if m.tr.Lang() == "en" {
		langName = "English (en)"
	}
	type row struct{ label, value, hint string }
	rows := [numSettings]row{
		setLang:     {m.T("lbl_language"), langName, m.T("tui_set_toggle")},
		setQuality:  {m.T("lbl_default_tier"), nz(m.tierLabel(m.rinfo.DefaultTier)), m.T("tui_set_cycle")},
		setSharing:  {m.T("lbl_sharing"), m.sharingText(), m.sharingHint()},
		setPassword: {m.passwordLabel(), "", ""},
		setBackup:   {m.T("tui_set_backup"), "", m.T("tui_set_backup_hint")},
		setImport:   {m.T("tui_set_import"), "", m.T("tui_set_import_hint")},
		setRestore:  {m.T("tui_set_restore"), "", m.T("tui_set_restore_hint")},
	}
	var out []string
	out = append(out, " "+m.sectionTitle(m.T("tui_tab_settings")), "")
	for i, r := range rows {
		line := chart.Pad(r.label, 28, chart.Left) + " " + r.value
		if r.hint != "" {
			line += "  " + m.st.Dim(r.hint)
		}
		if i == m.set.l.cur {
			out = append(out, " "+m.selectRow(line, m.w-2))
		} else {
			out = append(out, " "+m.plainRow(line))
		}
	}
	out = append(out, "", " "+m.sectionTitle(m.T("tui_about")), "")
	ver := nz(m.opt.Version)
	if m.me.Version != "" {
		ver = m.me.Version
	}
	kv := func(k, v string) string { return "   " + m.st.Dim(chart.Pad(k, 26, chart.Left)) + " " + v }
	api := m.me.APIBase
	if api == "" {
		api = m.ov.URLs["local_api"]
	}
	out = append(out, kv(m.T("tui_about_version"), ver))
	if m.me.Edition != "" { // eski sunucu paketi bildirmez
		out = append(out, kv(m.T("tui_about_edition"), edition.Label(m.me.Edition, m.tr.Lang())))
	}
	out = append(out,
		kv(m.T("lbl_api"), nz(api)),
		kv(m.T("lbl_admin"), nz(m.opt.BaseURL)),
		kv(m.T("tui_about_config"), tailPath(nz(m.opt.ConfigPath), m.w-32)),
		kv(m.T("tui_about_data"), tailPath(nz(m.opt.DataDir), m.w-32)),
		kv(m.T("tui_about_login"), m.loginMethodText()),
	)
	return out
}

func (m Model) setKey(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	switch keyName(msg) {
	case "up", "k":
		m.set.l.move(-1, numSettings, numSettings)
	case "down", "j":
		m.set.l.move(1, numSettings, numSettings)
	case "enter", "space":
		return m.setActivate(m.set.l.cur)
	}
	return m, nil
}

func (m Model) setActivate(i int) (Model, tea.Cmd) {
	api := m.api
	switch i {
	case setLang:
		next := "en"
		if m.tr.Lang() == "en" {
			next = "tr"
		}
		return m, m.act(func(ctx context.Context) actMsg {
			if err := api.PutSettings(ctx, map[string]any{"language": next}); err != nil {
				return actMsg{err: err}
			}
			return actMsg{reload: true, then: func(m Model) Model {
				m.tr = cli.NewTranslator(next)
				m.langFixed = false
				return m
			}}
		})
	case setQuality:
		cur := m.rinfo.DefaultTier
		next := tierOrder[0]
		for j, t := range tierOrder {
			if t == cur {
				next = tierOrder[(j+1)%len(tierOrder)]
			}
		}
		return m, m.act(func(ctx context.Context) actMsg {
			if err := api.PutDefaultTier(ctx, next); err != nil {
				return actMsg{err: err}
			}
			return actMsg{ok: m.T("tui_quality_set", m.tierLabel(next)), reload: true}
		})
	case setSharing:
		if !m.hasSet || m.share.Mode == "" || m.share.Mode == "off" {
			return m.say("warn", m.TB("tui_sharing_browser"))
		}
		m.dlg = m.confirmDialog(m.T("lbl_sharing"), m.T("tui_sharing_off_confirm"), func(m Model) (Model, tea.Cmd) {
			return m, m.act(func(ctx context.Context) actMsg {
				if err := api.SharingOff(ctx); err != nil {
					return actMsg{err: err}
				}
				return actMsg{ok: m.T("sharing_now_off"), reload: true}
			})
		})
	case setPassword:
		if m.me.SetupRequired {
			m.dlg = m.setupDialog()
		} else {
			m.dlg = m.passwordDialog("")
		}
	case setBackup:
		name := "tekno-llm-router-" + time.Now().UTC().Format("20060102-150405") + ".json"
		if m.opt.Cwd != "" {
			name = filepath.Join(m.opt.Cwd, name) // mutlak yol: dosyanın nereye yazılacağı görünsün
		}
		var d *dialog
		d = m.formDialog(m.T("tui_set_backup"), m.T("backup_warning"), []string{m.T("tui_backup_path")}, nil, []string{name},
			func(m Model, v []string) (Model, tea.Cmd) {
				path := strings.TrimSpace(v[0])
				if path == "" {
					d.note = m.T("tui_backup_path_required")
					m.dlg = d
					return m, nil
				}
				return m, m.exportBackup(path, false)
			})
		m.dlg = d
	case setImport, setRestore:
		title, note, replace := m.T("tui_set_import"), m.T("tui_import_note"), m.set.l.cur == setRestore
		if replace {
			title, note = m.T("tui_set_restore"), m.T("tui_restore_note")
		}
		var d *dialog
		d = m.formDialog(title, note, []string{m.T("tui_backup_path")}, nil, nil,
			func(m Model, v []string) (Model, tea.Cmd) {
				path := strings.TrimSpace(v[0])
				if path == "" {
					d.note = m.T("tui_backup_path_required")
					m.dlg = d
					return m, nil
				}
				if !replace {
					return m, m.importBackup(path, "merge")
				}
				if _, err := m.readBackup(expandHome(path)); err != nil {
					d.note = err.Error()
					m.dlg = d
					return m, nil
				}
				m.dlg = m.confirmDialog(title, m.T("confirm_backup_replace"), func(m Model) (Model, tea.Cmd) {
					return m, m.importBackup(path, "replace")
				})
				return m, nil
			})
		m.dlg = d
	}
	return m, nil
}

// importBackup, dosyadaki yedeği mevcut yapılandırmayla birleştirir.
func (m Model) importBackup(path, mode string) tea.Cmd {
	api := m.api
	path = expandHome(path)
	return m.act(func(ctx context.Context) actMsg {
		data, err := m.readBackup(path)
		if err != nil {
			return actMsg{err: err}
		}
		res, err := api.ImportBackup(ctx, data, mode)
		if err != nil {
			return actMsg{err: err}
		}
		msg := m.T("backup_imported", res.Providers, res.People, res.PeopleSkipped)
		if len(res.Warnings) > 0 {
			msg += " · " + strings.Join(res.Warnings, " · ")
		}
		return actMsg{ok: msg}
	})
}

func (m Model) readBackup(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	data, ok := cli.BackupPayload(data)
	if !ok {
		return nil, errors.New(m.T("err_backup_invalid", path))
	}
	return data, nil
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

// exportBackup, yedeği indirip 0600 izinle dosyaya yazar; dosya varsa önce sorar.
func (m Model) exportBackup(path string, overwrite bool) tea.Cmd {
	api := m.api
	path = expandHome(path)
	return m.act(func(ctx context.Context) actMsg {
		if _, err := os.Stat(path); err == nil && !overwrite {
			return actMsg{dlg: m.confirmDialog(m.T("tui_set_backup"), m.T("err_file_exists", path), func(m Model) (Model, tea.Cmd) {
				return m, m.exportBackup(path, true)
			})}
		}
		data, _, err := api.ExportBackup(ctx)
		if err != nil {
			return actMsg{err: err}
		}
		if err := cli.WriteFileAtomic(path, data, 0o600); err != nil {
			return actMsg{err: err}
		}
		abs, aerr := filepath.Abs(path)
		if aerr != nil {
			abs = path
		}
		return actMsg{ok: m.T("backup_written", abs, len(data))}
	})
}

// passwordLabel, Ayarlar satırının adıdır: parola yokken "belirle", varken "değiştir".
func (m Model) passwordLabel() string {
	if m.me.SetupRequired {
		return m.T("tui_set_password_first")
	}
	return m.T("tui_set_password")
}

// setupDialog, ilk kurulumda yönetim parolasını belirleme formunu kurar
// (mevcut parola sorulmaz; sunucuyla aynı kurallar).
func (m Model) setupDialog() *dialog {
	api := m.api
	var d *dialog
	reopen := func(m Model, msg string) Model {
		d.note = msg
		m.dlg = d
		return m
	}
	d = m.formDialog(m.T("tui_set_password_first"), m.T("tui_setup_hint"),
		[]string{m.T("prompt_new_password"), m.T("prompt_repeat_password")},
		[]bool{true, true}, nil, func(m Model, v []string) (Model, tea.Cmd) {
			nw, rep := v[0], v[1]
			switch {
			case nw != rep:
				return reopen(m, m.T("err_password_mismatch")), nil
			case len([]rune(nw)) < 6:
				return reopen(m, m.T("tui_pw_short")), nil
			}
			return m, m.act(func(ctx context.Context) actMsg {
				if err := api.Setup(ctx, nw); err != nil {
					var ae *cli.APIError
					if errors.As(err, &ae) {
						msg := ae.Message
						return actMsg{then: func(m Model) Model { return reopen(m, msg) }}
					}
					return actMsg{err: err}
				}
				return actMsg{ok: m.T("password_set"), then: func(m Model) Model { m.me.SetupRequired = false; return m }}
			})
		})
	return d
}

// passwordDialog, yönetim parolası değiştirme formunu kurar (sunucuyla aynı kurallar).
func (m Model) passwordDialog(note string) *dialog {
	api := m.api
	var d *dialog
	reopen := func(m Model, msg string) Model {
		d.note = msg
		m.dlg = d
		return m
	}
	d = m.formDialog(m.T("tui_set_password"), m.T("tui_pw_hint"),
		[]string{m.T("prompt_current_password"), m.T("prompt_new_password"), m.T("prompt_repeat_password")},
		[]bool{true, true, true}, nil, func(m Model, v []string) (Model, tea.Cmd) {
			cur, nw, rep := v[0], v[1], v[2]
			switch {
			case nw != rep:
				return reopen(m, m.T("err_password_mismatch")), nil
			case len([]rune(nw)) < 6:
				return reopen(m, m.T("tui_pw_short")), nil
			case nw == cur:
				return reopen(m, m.T("tui_pw_same")), nil
			}
			return m, m.act(func(ctx context.Context) actMsg {
				err := api.ChangePassword(ctx, cur, nw)
				if err == nil {
					return actMsg{ok: m.T("password_changed")}
				}
				var ae *cli.APIError
				if errors.As(err, &ae) {
					msg := ae.Message
					switch {
					case ae.Status == 429:
						msg = m.T("tui_pw_throttled", int(cli.Num(ae.Data["retry_after"])))
					case ae.Status == 401:
						msg = m.T("tui_pw_wrong")
					}
					return actMsg{then: func(m Model) Model { return reopen(m, msg) }}
				}
				return actMsg{err: err}
			})
		})
	d.note = note
	return d
}
