package tui

import (
	"context"
	"sort"
	"strconv"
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
	// showHidden true iken model bölmesi "Gizlenenler" listesini gösterir.
	showHidden bool
}

func (p *provUI) fix(m Model) {
	// gizli model kalmadıysa Gizlenenler görünümü kendiliğinden kapanır
	if p.showHidden && m.hiddenCount() == 0 {
		p.showHidden, m.prov.showHidden = false, false
	}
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

// parked, bekletilen (sınırı dolmuş) modellerin sağlık kayıtlarıdır; providerID
// boşsa hepsi.
func (m Model) parked(providerID string) []cli.HealthRow {
	var out []cli.HealthRow
	for _, h := range m.ov.Health {
		if !h.DisabledUntil.After(m.now()) {
			continue
		}
		if providerID != "" {
			if md, ok := m.modelByID(h.ModelID); !ok || md.ProviderID() != providerID {
				continue
			}
		}
		out = append(out, h)
	}
	return out
}

func (m Model) selectedModelID() string {
	models := m.provModels()
	if m.prov.ml.cur < 0 || m.prov.ml.cur >= len(models) {
		return ""
	}
	return models[m.prov.ml.cur].ID()
}

// unparkAll, onaydan sonra bütün bekletmeleri kaldırır.
func (m Model) unparkAll() (Model, tea.Cmd) {
	if len(m.parked("")) == 0 {
		return m.say("warn", m.T("parked_none"))
	}
	api := m.api
	m.dlg = m.confirmDialog(m.T("tui_unpark_title"), m.T("confirm_unpark_all"), func(m Model) (Model, tea.Cmd) {
		return m, m.act(func(ctx context.Context) actMsg {
			if err := api.ClearAllHealth(ctx); err != nil {
				return actMsg{err: err}
			}
			return actMsg{ok: m.T("unparked_all"), reload: true}
		})
	})
	return m, nil
}

// unpark, seçili modelin bekletmesini onaydan sonra kaldırır.
func (m Model) unpark() (Model, tea.Cmd) {
	id := m.selectedModelID()
	found := false
	for _, h := range m.parked("") {
		found = found || h.ModelID == id
	}
	if !found {
		return m.say("warn", m.T("not_parked", id))
	}
	api := m.api
	m.dlg = m.confirmDialog(m.T("tui_unpark_title"), m.T("tui_unpark_confirm", id), func(m Model) (Model, tea.Cmd) {
		return m, m.act(func(ctx context.Context) actMsg {
			if err := api.ClearHealth(ctx, id); err != nil {
				return actMsg{err: err}
			}
			return actMsg{ok: m.T("unparked", id), reload: true}
		})
	})
	return m, nil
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
		if md.ProviderID() != pv.ID() || md.Hidden() != m.prov.showHidden {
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

// hiddenCount, seçili sağlayıcının gizlenen modellerinin sayısıdır.
func (m Model) hiddenCount() int {
	pv, ok := m.selectedProvider()
	if !ok {
		return 0
	}
	n := 0
	for _, md := range m.models {
		if md.ProviderID() == pv.ID() && md.Hidden() {
			n++
		}
	}
	return n
}

func (m Model) providerCounts(id string) (on, total int) {
	for _, md := range m.models {
		if md.ProviderID() == id && !md.Hidden() {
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
	if plan := pv.Plan(m.tr); plan != "" { // ayrı satır: dar terminalde durum satırında kesilmesin
		out = append(out, strings.ToLower(m.T("col_plan"))+": "+m.st.Warn(plan))
	}
	if pv.NoAutoAdd() {
		out = append(out, m.st.Warn(m.T("no_auto_add")))
	}
	if h := pv.SessionHeader(); h != "" {
		out = append(out, m.T("tui_session_header")+": "+h)
	}
	// satır sayısı yalnız "bekleyen var mı"ya bağlı: provModelRows ve fare hesabı buna dayanır
	if parked := m.parked(pv.ID()); len(parked) > 0 {
		h := parked[0]
		if m.prov.focus == 1 {
			if id := m.selectedModelID(); id != "" {
				for _, x := range parked {
					if x.ModelID == id {
						h = x
					}
				}
			}
		}
		line := m.T("tui_parked_until", m.fmtTS(h.DisabledUntil), cli.ParkReason(m.tr, h.LastError), h.ModelID)
		if len(parked) > 1 {
			line = "+" + itoa(len(parked)-1) + " · " + line
		}
		out = append(out, m.st.Warn(line))
	}
	if pv.BaseURL() != "" {
		out = append(out, m.T("tui_address")+": "+pv.BaseURL())
	}
	cnt := m.T("tui_models_count", on, total)
	if h := m.hiddenCount(); h > 0 {
		cnt += m.st.Dim("  ·  " + m.T("tui_hidden_count", h))
	}
	out = append(out, cnt)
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
	if m.prov.showHidden {
		mh = m.T("tui_hidden_title")
	}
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
		empty := "tui_no_models"
		if m.prov.showHidden {
			empty = "tui_no_hidden"
		} else if m.hiddenCount() > 0 {
			empty = "tui_all_hidden"
		}
		right = append(right, m.st.Dim(m.T(empty)))
	}
	// Model kimliği öncelikli: sığmıyorsa önce kalite, sonra bağlam sütunu atılır.
	need := 0
	for i := lo2; i < hi2; i++ {
		need = max(need, dw(freeName(models[i])))
	}
	avail := rw - 2 - 2 // simge + boşluklar
	tailOf := func(md cli.Model, v int) string {
		window := "?" // bağlam bilinmiyor
		if n := cli.Num(md["context_window"]); n > 0 {
			window = chart.Compact(n)
		}
		ctx := chart.Pad(window, 6, chart.Right)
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
		parked := false
		for _, h := range m.ov.Health {
			parked = parked || h.ModelID == md.ID() && h.DisabledUntil.After(m.now())
		}
		switch {
		case parked:
			sym = m.st.Warn("‖")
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
		line := sym + " " + cell(freeName(md), max(6, nameW), chart.Left)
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
		case "a":
			return m.provAddModel()
		case "c":
			return m.unpark()
		case "C":
			return m.unparkAll()
		case "H":
			return m.provToggleHidden(), nil
		case "-":
			if !m.prov.showHidden && m.prov.ml.cur < len(models) {
				return m.provModelAction("hide", models[m.prov.ml.cur].ID())
			}
		case "z":
			if !m.prov.showHidden && m.prov.ml.cur < len(models) {
				md := models[m.prov.ml.cur]
				id, free := md.ID(), !md.Free()
				return m, m.act(func(ctx context.Context) actMsg {
					if err := api.SetModelFree(ctx, id, free); err != nil {
						return actMsg{err: err}
					}
					if free {
						return actMsg{ok: m.T("model_free_done", id), reload: true}
					}
					return actMsg{ok: m.T("model_unfree_done", id), reload: true}
				})
			}
		case "w":
			if !m.prov.showHidden && m.prov.ml.cur < len(models) {
				return m.provEditContext(models[m.prov.ml.cur])
			}
		case "u", "enter":
			if m.prov.showHidden && m.prov.ml.cur < len(models) {
				return m.provModelAction("unhide", models[m.prov.ml.cur].ID())
			}
		case "x":
			if m.prov.showHidden && m.prov.ml.cur < len(models) {
				id := models[m.prov.ml.cur].ID()
				m.dlg = m.confirmDialog(id, m.T("tui_remove_confirm", id), func(m Model) (Model, tea.Cmd) {
					return m.provModelAction("remove", id)
				})
			}
		case "space":
			if !m.prov.showHidden && m.prov.ml.cur < len(models) {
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
	case "H":
		return m.provToggleHidden(), nil
	case "C":
		return m.unparkAll()
	}
	if m.prov.showHidden && m.hiddenCount() == 0 { // gizli modeli olmayan sağlayıcıya geçildi
		m.prov.showHidden = false
	}
	if !ok {
		return m, nil
	}
	id, name := pv.ID(), pv.Name()
	switch k {
	case "a":
		return m.provAddModel()
	case "p":
		if pv.Kind() == "claudecode" {
			return m.say("warn", m.T("tui_sub_bridge"))
		}
		sub := !pv.Subscription()
		return m, m.act(func(ctx context.Context) actMsg {
			if err := api.SetProviderSubscription(ctx, id, sub); err != nil {
				return actMsg{err: err}
			}
			if sub {
				return actMsg{ok: m.T("provider_subscription_on", name), reload: true}
			}
			return actMsg{ok: m.T("provider_subscription_off", name), reload: true}
		})
	case "b":
		var items []pickItem
		for _, b := range []string{"", "free", "subscription", "credit"} {
			label := m.T("tui_billing_auto")
			if b != "" {
				label = m.T("tui_billing_" + b)
			}
			items = append(items, pickItem{key: b, label: label})
		}
		m.dlg = m.pickerDialog(m.T("tui_billing_title", name), items, "", func(m Model, it pickItem) (Model, tea.Cmd) {
			return m, m.act(func(ctx context.Context) actMsg {
				if err := api.SetProviderBilling(ctx, id, it.key); err != nil {
					return actMsg{err: err}
				}
				return actMsg{ok: m.T("provider_billing_set", name, it.label), reload: true}
			})
		})
		m.dlg.footer = m.T("tui_select_hint")
		for i, it := range items { // imleç geçerli değerden başlar
			if it.key == pv.Billing() {
				m.dlg.picker.l.cur = i
			}
		}
	case "N":
		on := pv.NoAutoAdd() // açık olan tersine döner
		return m, m.act(func(ctx context.Context) actMsg {
			if err := api.SetProviderAutoAdd(ctx, id, on); err != nil {
				return actMsg{err: err}
			}
			word := "off"
			if on {
				word = "on"
			}
			return actMsg{ok: m.T("provider_autoadd_set", name, word), reload: true}
		})
	case "o":
		m.dlg = m.formDialog(m.T("tui_header_title", name), m.T("tui_header_note"), []string{m.T("tui_session_header")},
			nil, []string{pv.SessionHeader()}, func(m Model, v []string) (Model, tea.Cmd) {
				header := strings.TrimSpace(v[0])
				return m, m.act(func(ctx context.Context) actMsg {
					if err := api.SetProviderSessionHeader(ctx, id, header); err != nil {
						return actMsg{err: err}
					}
					if header == "" {
						return actMsg{ok: m.T("provider_header_cleared", name), reload: true}
					}
					return actMsg{ok: m.T("provider_header_set", name, header), reload: true}
				})
			})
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

// freeName, "ücretsiz" işaretli modelin adının önüne $0 koyar.
func freeName(md cli.Model) string {
	if md.Free() {
		return "$0 " + md.ID()
	}
	return md.ID()
}

// provToggleHidden, model bölmesini görünür modeller ile Gizlenenler arasında değiştirir.
func (m Model) provToggleHidden() Model {
	if !m.prov.showHidden && m.hiddenCount() == 0 {
		m, _ = m.say("warn", m.T("tui_no_hidden"))
		return m
	}
	m.prov.showHidden = !m.prov.showHidden
	m.prov.ml = list{}
	m.prov.fix(m)
	return m
}

// provAddModel, seçili sağlayıcıya listede çıkmayan bir modeli elle ekleyen formu açar.
func (m Model) provAddModel() (Model, tea.Cmd) {
	pv, ok := m.selectedProvider()
	if !ok {
		return m, nil
	}
	if pv.Kind() == "claudecode" {
		return m.say("warn", m.T("tui_add_bridge"))
	}
	api, pid := m.api, pv.ID()
	m.dlg = m.formDialog(m.T("tui_addmodel_title", pv.Name()), m.T("tui_addmodel_note"),
		[]string{m.T("tui_addmodel_id"), m.T("tui_addmodel_name")}, []bool{false, false}, nil,
		func(m Model, v []string) (Model, tea.Cmd) {
			up, name := strings.TrimSpace(v[0]), strings.TrimSpace(v[1])
			if up == "" {
				return m.say("bad", m.T("tui_addmodel_empty"))
			}
			return m, m.act(func(ctx context.Context) actMsg {
				md, err := api.AddModel(ctx, pid, up, name)
				if err != nil {
					return actMsg{err: err}
				}
				return actMsg{ok: m.T("model_added", md.ID()), reload: true}
			})
		})
	return m, nil
}

// provEditContext, seçili modelin bağlam penceresini sorar (0 = bilinmiyor).
func (m Model) provEditContext(md cli.Model) (Model, tea.Cmd) {
	api, id := m.api, md.ID()
	current := strconv.FormatInt(int64(cli.Num(md["context_window"])), 10)
	m.dlg = m.formDialog(m.T("tui_context_title", id), m.T("tui_context_note"),
		[]string{m.T("tui_context_label")}, []bool{false}, []string{current},
		func(m Model, v []string) (Model, tea.Cmd) {
			n, err := strconv.ParseInt(strings.TrimSpace(v[0]), 10, 64)
			if err != nil || n < 0 {
				return m.say("bad", m.T("tui_context_bad"))
			}
			return m, m.act(func(ctx context.Context) actMsg {
				if err := api.SetModelContext(ctx, id, n); err != nil {
					return actMsg{err: err}
				}
				return actMsg{ok: m.T("model_context_done", id, n), reload: true}
			})
		})
	return m, nil
}

// provModelAction, bir modeli gizler / geri getirir / kalıcı siler. Kaydedilmemiş bir
// yönlendirme taslağı varken yapılmaz: sunucu yönlendirmeleri değiştirir, taslak ezilirdi.
func (m Model) provModelAction(kind, id string) (Model, tea.Cmd) {
	if m.routingDirty() {
		return m.say("warn", m.T("tui_draft_block"))
	}
	api := m.api
	return m, m.act(func(ctx context.Context) actMsg {
		var routes []string
		var err error
		switch kind {
		case "hide":
			routes, err = api.HideModel(ctx, id)
		case "unhide":
			routes, err = api.UnhideModel(ctx, id)
		default:
			routes, err = api.RemoveModel(ctx, id)
		}
		if err != nil {
			return actMsg{err: err}
		}
		return actMsg{ok: m.T("model_"+kind+"_done", id, len(routes)), reload: true}
	})
}
