package tui

import (
	"context"
	"regexp"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/tekinaltun/llm-router/internal/cli"
	"github.com/tekinaltun/llm-router/internal/cli/chart"
)

// rroute, düzenlenen bir özel yönlendirmedir. raw sunucudan gelen ham alanları
// taşır; kaydederken yalnız düzenleyicinin sahip olduğu alanlar değişir.
type rroute struct {
	raw    map[string]any
	name   string
	mode   string
	prompt string
	models []string
	// freeOnly: yalnız ücretsiz ve yerel modeller kullanılır.
	freeOnly bool
}

// routeUI, yönlendirme sekmesinin durumudur. Düzenlemeler yerel bir taslakta
// (draft) kalır; sunucuya yalnız `s` ile gider (web düzenleyicisiyle aynı).
type routeUI struct {
	sel       list // yönlendirmeler
	ml        list // seçili yönlendirmenin modelleri
	focus     int  // 0 yönlendirmeler, 1 modeller
	draft     []rroute
	hasDraft  bool
	renames   map[string]string // özgün ad -> güncel ad (kural başvurularını taşımak için)
	elsewhere bool              // yapılandırma başka yerde değişti (taslak kirliyken)
}

var routeNameRe = regexp.MustCompile(`^[\p{L}\p{N}._·& -]{1,40}$`)

var routeModes = []string{"fallback", "round_robin", "random", "balanced"}

// Yönlendirme nesnesinde bir özel yönlendirmeyi adıyla gösteren alanlar.
const (
	refExplicit   = "explicit_fallback_route"
	refBackground = "background_route"
)

// refName, başvurunun taslaktaki karşılığını verir: yeniden adlandırılan yönlendirme
// izlenir, silinene yapılan başvuru boşalır.
func refName(routing map[string]any, key string, routes []rroute, renames map[string]string) string {
	n := cli.Str(routing[key])
	if v, ok := renames[n]; ok {
		n = v
	}
	for _, r := range routes {
		if r.name == n {
			return n
		}
	}
	return ""
}

func normMode(m string) string {
	if m == "" {
		return "fallback"
	}
	return m
}

// routesFrom, ham yönlendirme haritasından yönlendirmeleri çıkarır.
func routesFrom(routing map[string]any) []rroute {
	arr, _ := routing["routes"].([]any)
	out := make([]rroute, 0, len(arr))
	for _, x := range arr {
		mp := cli.Map(x)
		if mp == nil {
			continue
		}
		out = append(out, rroute{raw: mp, name: cli.Str(mp["name"]), mode: normMode(cli.Str(mp["mode"])),
			prompt: cli.Str(mp["prompt"]), models: cli.StrList(mp["models"]), freeOnly: cli.Bool(mp["free_only"])})
	}
	return out
}

func copyRoutes(in []rroute) []rroute {
	out := make([]rroute, len(in))
	for i, r := range in {
		r.models = append([]string(nil), r.models...)
		out[i] = r
	}
	return out
}

func routesEqual(a, b []rroute) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if x.name != y.name || normMode(x.mode) != normMode(y.mode) || x.prompt != y.prompt || x.freeOnly != y.freeOnly || len(x.models) != len(y.models) {
			return false
		}
		for j := range x.models {
			if x.models[j] != y.models[j] {
				return false
			}
		}
	}
	return true
}

func (m Model) baseRoutes() []rroute { return routesFrom(m.rinfo.Routing) }

// curRoutes, ekranda gösterilen yönlendirmelerdir (taslak varsa o).
func (m Model) curRoutes() []rroute {
	if m.rt.hasDraft {
		return m.rt.draft
	}
	return m.baseRoutes()
}

func (m Model) routingDirty() bool { return m.rt.hasDraft }

// editRoutes, yönlendirmeleri taslağa yazar; sunucudakiyle aynıysa taslağı atar.
func (m Model) editRoutes(next []rroute) Model {
	if routesEqual(next, m.baseRoutes()) {
		m.rt.draft, m.rt.hasDraft, m.rt.renames = nil, false, nil
		return m
	}
	m.rt.draft, m.rt.hasDraft = copyRoutes(next), true
	return m
}

// onRouting, sunucudan gelen yönlendirmeyi işler.
func (m Model) onRouting(info cli.RoutingInfo) Model {
	hadBase := m.hasRt
	old := m.baseRoutes()
	m.rinfo, m.hasRt = info, true
	nb := m.baseRoutes()
	if m.rt.hasDraft {
		if routesEqual(m.rt.draft, nb) {
			m.rt.draft, m.rt.hasDraft, m.rt.renames, m.rt.elsewhere = nil, false, nil, false
		} else if hadBase && !routesEqual(old, nb) {
			m.rt.elsewhere = true
		}
	} else {
		m.rt.elsewhere = false
	}
	m.rt.fix(m)
	return m
}

func (r *routeUI) fix(m Model) {
	routes := m.curRoutes()
	r.sel.fix(len(routes), m.routeRows())
	if len(routes) == 0 {
		r.ml, r.focus = list{}, 0
		return
	}
	r.ml.fix(len(routes[r.sel.cur].models), m.routeRows())
}

// routeLeftW: dar ekranda sol bölme küçülür, model adlarına yer kalır.
func (m Model) routeLeftW() int {
	if m.w < 110 {
		return clamp(m.w/3, 24, 40)
	}
	return clamp(m.w*2/5, 26, 40)
}

func (m Model) routeRows() int { return max(1, m.bodyH()-3) }

func (m Model) selectedRoute() (rroute, bool) {
	rs := m.curRoutes()
	if m.rt.sel.cur < 0 || m.rt.sel.cur >= len(rs) {
		return rroute{}, false
	}
	return rs[m.rt.sel.cur], true
}

func (m Model) modeLabel(mode string) string {
	return m.T("tui_mode_" + normMode(mode))
}

func (m Model) modelByID(id string) (cli.Model, bool) {
	for _, md := range m.models {
		if md.ID() == id {
			return md, true
		}
	}
	return nil, false
}

func (m Model) providerName(id string) string {
	for _, pv := range m.provs {
		if pv.ID() == id {
			return pv.Name()
		}
	}
	return id
}

func (m Model) modelLabel(md cli.Model) string {
	name := md.Name()
	if name == "" {
		name = md.ID()
	}
	suffix := " (" + m.providerName(md.ProviderID()) + ")"
	name = strings.TrimSuffix(name, suffix)
	return name
}

var tierOrder = []string{"ekonomik", "dengeli", "en-iyi"}

func (m Model) tierLabel(t string) string {
	switch t {
	case "ekonomik":
		return m.T("tui_tier_ekonomik")
	case "dengeli":
		return m.T("tui_tier_dengeli")
	case "en-iyi":
		return m.T("tui_tier_en_iyi")
	}
	return t
}

func (m Model) routingBody() []string {
	if !m.hasRt {
		return []string{" " + m.st.Dim(m.T("tui_loading"))}
	}
	// satır 0: varsayılan kalite
	var opts []string
	for _, t := range tierOrder {
		if t == m.rinfo.DefaultTier {
			opts = append(opts, m.st.Rev(m.st.Bold(" "+m.tierLabel(t)+" ")))
		} else {
			opts = append(opts, " "+m.tierLabel(t)+" ")
		}
	}
	l0 := " " + m.T("tui_default_quality") + ": " + strings.Join(opts, "") + m.st.Dim("  (t)")
	// satır 1: bildirim
	l1 := ""
	switch {
	case m.rt.hasDraft && m.rt.elsewhere:
		l1 = " " + m.st.Warn("! "+m.T("tui_rt_elsewhere"))
	case m.rt.hasDraft:
		l1 = " " + m.st.Warn("● "+m.T("tui_rt_unsaved"))
	case m.rt.elsewhere:
		l1 = " " + m.st.Warn("! "+m.T("tui_rt_elsewhere"))
	}
	routes := m.curRoutes()
	// yedek ve arka plan yönlendirmeleri aynı satırda; ek satır düzeni kaydırmaz
	var renames map[string]string
	if m.rt.hasDraft {
		renames = m.rt.renames
	}
	ref := func(label, key string) string {
		return m.T(label) + ": " + nz(refName(m.rinfo.Routing, key, routes, renames))
	}
	refs := ref("tui_rt_explicit", refExplicit) + " (f) · " + ref("tui_rt_background", refBackground) + " (b)"
	if l1 == "" {
		l1 = " " + m.st.Dim(refs)
	} else {
		l1 += m.st.Dim("  " + refs)
	}
	lw := m.routeLeftW()
	rw := m.w - 1 - lw - 3
	rows := m.routeRows()
	// başlıklar
	lh := m.st.AccentBold(m.T("tui_routes")) + m.st.Dim(" ("+itoa(len(routes))+")")
	if m.rt.focus == 0 {
		lh = m.st.Rev(" " + plain(lh) + " ")
	}
	left := []string{lh}
	var right []string
	sel, hasSel := m.selectedRoute()
	rh := m.st.AccentBold(m.T("tui_route_models"))
	if hasSel {
		free := ""
		if sel.freeOnly { // dar ekranda kesilmesin diye model sayısından önce
			free = " · " + m.T("free_only")
		}
		rh = m.st.AccentBold(sel.name) + m.st.Dim(" · "+m.modeLabel(sel.mode)+free+" · "+m.T("tui_n_models", len(sel.models)))
		if m.rt.focus == 1 {
			rh = m.st.Rev(" " + plain(rh) + " ")
		}
	}
	right = append(right, rh)
	lo, hi := m.rt.sel.window(len(routes), rows)
	if len(routes) == 0 {
		left = append(left, m.st.Dim(m.T("routes_none")))
	}
	for i := lo; i < hi; i++ {
		r := routes[i]
		modeW := 10
		if lw < 30 { // dar sol bölmede mod sütunu daralır, yönlendirme adına yer kalır
			modeW = 8
		}
		tail := cell(m.modeLabel(r.mode), modeW, chart.Left) + " " + chart.Pad(itoa(len(r.models)), 3, chart.Right)
		name := cell(r.name, max(4, lw-2-dw(tail)-1), chart.Left)
		line := name + " " + m.st.Dim(tail)
		switch {
		case i == m.rt.sel.cur && m.rt.focus == 0:
			left = append(left, m.selectRow(line, lw))
		case i == m.rt.sel.cur:
			left = append(left, m.st.Bold("▸ "+plain(line)))
		default:
			left = append(left, m.plainRow(line))
		}
	}
	if hasSel {
		if sel.prompt != "" {
			right = append(right, m.st.Dim(cell(m.T("route_prompt", sel.prompt), rw, chart.Left)))
		}
		lo2, hi2 := m.rt.ml.window(len(sel.models), rows)
		if len(sel.models) == 0 {
			right = append(right, m.st.Dim(m.T("route_empty")))
		}
		// Model adı öncelikli: sığmıyorsa önce sağlayıcı etiketi, sonra kalite atılır.
		type mrow struct {
			text string
			opts [3]string // tam, yalnız kalite, boş
		}
		var mrows []mrow
		need := 0
		for i := lo2; i < hi2; i++ {
			id := sel.models[i]
			r := mrow{text: id}
			if md, ok := m.modelByID(id); ok {
				r.text = m.modelLabel(md)
				off := ""
				if !md.Enabled() {
					off = " · " + m.T("state_off")
				}
				r.opts = [3]string{m.providerName(md.ProviderID()) + " · " + md.Quality() + off, md.Quality() + off, ""}
			} else if m.hasMod {
				r.opts = [3]string{m.T("tui_model_unknown"), m.T("tui_model_unknown"), ""}
			}
			need = max(need, dw(r.text))
			mrows = append(mrows, r)
		}
		numW := 4
		avail := rw - 2 - numW - 1 // sıra + boşluk dışında kalan
		variant := 2
		for v := 0; v < 3; v++ {
			w := 0
			for _, r := range mrows {
				w = max(w, dw(r.opts[v]))
			}
			if w == 0 || need+2+w <= avail {
				variant = v
				break
			}
		}
		for k, r := range mrows {
			i := lo2 + k
			num := chart.Pad(itoa(i+1)+".", numW, chart.Right)
			extra := r.opts[variant]
			nameW := avail
			if extra != "" {
				nameW = avail - 2 - dw(extra)
			}
			line := num + " " + cell(r.text, max(6, nameW), chart.Left)
			if extra != "" {
				line += "  " + m.st.Dim(extra)
			}
			if i == m.rt.ml.cur && m.rt.focus == 1 {
				right = append(right, m.selectRow(line, rw))
			} else {
				right = append(right, m.plainRow(line))
			}
		}
	}
	out := []string{l0, l1}
	sep := m.st.Dim(" │ ")
	n := min(max(len(left), len(right)), m.bodyH()-2)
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

func (m Model) routingHints() []string {
	base := []string{"t " + m.T("tui_h_quality"), "f " + m.T("tui_h_explicit"), "b " + m.T("tui_h_background")}
	if m.routingDirty() {
		base = append([]string{"s " + m.T("tui_h_save"), "u " + m.T("tui_h_discard")}, base...)
	}
	if m.rt.focus == 1 {
		return append([]string{"⇧↑↓ " + m.T("tui_h_move"), "a " + m.T("tui_h_add"), "d " + m.T("tui_h_remove"), "x " + m.T("tui_h_hide"), "←/Esc " + m.T("tui_h_back")}, base...)
	}
	return append([]string{"n " + m.T("tui_h_new"), "e " + m.T("tui_h_rename"), "d " + m.T("tui_h_delete"), "o " + m.T("tui_h_mode"), "F " + m.T("free_only"), "→ " + m.T("tui_h_models")}, base...)
}

// buildRoutingPayload, web'deki saveRoutes ile aynı yükü kurar: tüm yönlendirme nesnesi
// okunur, yalnız `rules` (yeniden adlandırma başvuruları) ve `routes` değişir; bilinmeyen
// alanlar korunur.
func buildRoutingPayload(routing map[string]any, routes []rroute, renames map[string]string) map[string]any {
	fix := func(n string) string {
		if v, ok := renames[n]; ok {
			return v
		}
		return n
	}
	payload := make(map[string]any, len(routing)+2)
	for k, v := range routing {
		payload[k] = v
	}
	rules := []any{}
	if arr, ok := routing["rules"].([]any); ok {
		for _, x := range arr {
			rm := cli.Map(x)
			if rm == nil {
				rules = append(rules, x)
				continue
			}
			nr := make(map[string]any, len(rm))
			for k, v := range rm {
				nr[k] = v
			}
			nr["primary"] = fix(cli.Str(rm["primary"]))
			fbs := []any{}
			for _, f := range cli.StrList(rm["fallbacks"]) {
				fbs = append(fbs, fix(f))
			}
			nr["fallbacks"] = fbs
			rules = append(rules, nr)
		}
	}
	payload["rules"] = rules
	out := make([]any, 0, len(routes))
	for _, r := range routes {
		mp := make(map[string]any, len(r.raw)+4)
		for k, v := range r.raw {
			mp[k] = v
		}
		ms := make([]any, len(r.models))
		for i, id := range r.models {
			ms[i] = id
		}
		mp["name"], mp["models"], mp["mode"], mp["prompt"] = r.name, ms, normMode(r.mode), r.prompt
		if r.freeOnly {
			mp["free_only"] = true
		} else {
			delete(mp, "free_only")
		}
		out = append(out, mp)
	}
	payload["routes"] = out
	for _, k := range []string{refExplicit, refBackground} {
		if _, ok := routing[k]; !ok {
			continue
		}
		if n := refName(routing, k, routes, renames); n != "" {
			payload[k] = n
		} else {
			delete(payload, k)
		}
	}
	return payload
}

// saveRoutes, taslağı sunucuya yazar.
func (m Model) saveRoutes() (Model, tea.Cmd) { return m.saveRoutesThen(nil, false) }

// saveRoutesThen, taslağı yazar; başarılıysa proceed uygulanır, quit ise çıkılır
// (kaydedilmemiş taslakla sekmeden/uygulamadan çıkarken "kaydet ve çık").
func (m Model) saveRoutesThen(proceed func(Model) Model, quit bool) (Model, tea.Cmd) {
	if !m.rt.hasDraft {
		return m, nil
	}
	api := m.api
	payload := buildRoutingPayload(m.rinfo.Routing, m.rt.draft, m.rt.renames)
	return m, m.act(func(ctx context.Context) actMsg {
		if err := api.PutRouting(ctx, payload); err != nil {
			return actMsg{err: err}
		}
		a := actMsg{ok: m.T("tui_rt_saved"), reload: true, then: func(m Model) Model {
			m.rinfo.Routing = payload
			m.rt.draft, m.rt.hasDraft, m.rt.renames, m.rt.elsewhere = nil, false, nil, false
			m.rt.fix(m)
			if proceed != nil {
				m = proceed(m)
			}
			return m
		}}
		if quit {
			a.after = tea.Quit
		}
		return a
	})
}

// discardRoutes, taslağı atar ve sunucudaki hâli yeniden okur.
func (m Model) discardRoutes() (Model, tea.Cmd) {
	m.rt.draft, m.rt.hasDraft, m.rt.renames, m.rt.elsewhere = nil, false, nil, false
	m.rt.fix(m)
	return m.refresh()
}

func (m Model) routeNameErr(name string, except int) string {
	if name != strings.TrimSpace(name) || !routeNameRe.MatchString(name) {
		return m.T("tui_route_name_invalid")
	}
	for i, r := range m.curRoutes() {
		if i != except && r.name == name {
			return m.T("tui_route_exists")
		}
	}
	return ""
}

// pickRef, yedek/arka plan yönlendirmesini seçtirir ve `t` gibi hemen kaydeder.
// Taslak kirliyken yapılmaz: yazılan nesne sunucudaki yönlendirmelerdir.
func (m Model) pickRef(key, title string) (Model, tea.Cmd) {
	if !m.hasRt {
		return m, nil
	}
	if m.routingDirty() {
		return m.say("warn", m.T("tui_draft_block"))
	}
	items := []pickItem{{key: "", label: m.T("tui_none_choice")}}
	for _, r := range m.baseRoutes() {
		items = append(items, pickItem{key: r.name, label: r.name})
	}
	api := m.api
	m.dlg = m.pickerDialog(m.T(title), items, m.T("routes_none"), func(m Model, it pickItem) (Model, tea.Cmd) {
		return m, m.act(func(ctx context.Context) actMsg {
			info, err := api.Routing(ctx)
			if err != nil {
				return actMsg{err: err}
			}
			if it.key == "" {
				delete(info.Routing, key)
			} else {
				info.Routing[key] = it.key
			}
			if err := api.PutRouting(ctx, info.Routing); err != nil {
				return actMsg{err: err}
			}
			return actMsg{ok: m.T("tui_rt_saved"), reload: true}
		})
	})
	m.dlg.footer = m.T("tui_select_hint")
	return m, nil
}

// modelCandidates, yönlendirmeye eklenebilecek (açık sağlayıcının açık, listede olmayan) modellerdir.
func (m Model) modelCandidates(have []string) []pickItem {
	enabledProv := map[string]bool{}
	for _, pv := range m.provs {
		if pv.Enabled() {
			enabledProv[pv.ID()] = true
		}
	}
	in := map[string]bool{}
	for _, id := range have {
		in[id] = true
	}
	var out []pickItem
	for _, md := range m.models {
		if !md.Enabled() || !enabledProv[md.ProviderID()] || in[md.ID()] {
			continue
		}
		out = append(out, pickItem{key: md.ID(), label: m.modelLabel(md) + " · " + m.providerName(md.ProviderID()) + " · " + md.Quality()})
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].label) < strings.ToLower(out[j].label) })
	return out
}

func (m Model) routingKey(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	k := keyName(msg)
	api := m.api
	// her iki bölmede geçerli tuşlar
	switch k {
	case "s":
		return m.saveRoutes()
	case "u":
		if m.rt.hasDraft {
			m.dlg = m.confirmDialog(m.T("tui_tab_routing"), m.T("route_discard_confirm"), func(m Model) (Model, tea.Cmd) { return m.discardRoutes() })
			return m, nil
		}
		if m.rt.elsewhere {
			return m.discardRoutes()
		}
		return m.refresh()
	case "f":
		return m.pickRef(refExplicit, "tui_rt_explicit")
	case "b":
		return m.pickRef(refBackground, "tui_rt_background")
	case "t":
		cur := m.rinfo.DefaultTier
		next := tierOrder[0]
		for i, t := range tierOrder {
			if t == cur {
				next = tierOrder[(i+1)%len(tierOrder)]
			}
		}
		return m, m.act(func(ctx context.Context) actMsg {
			if err := api.PutDefaultTier(ctx, next); err != nil {
				return actMsg{err: err}
			}
			return actMsg{ok: m.T("tui_quality_set", m.tierLabel(next)), reload: true}
		})
	}
	routes := m.curRoutes()
	rows := m.routeRows()
	if m.rt.focus == 1 {
		return m.routingModelsKey(k, routes, rows)
	}
	n := len(routes)
	switch k {
	case "up", "k":
		m.rt.sel.move(-1, n, rows)
		m.rt.ml = list{}
	case "down", "j":
		m.rt.sel.move(1, n, rows)
		m.rt.ml = list{}
	case "pgup":
		m.rt.sel.move(-rows, n, rows)
		m.rt.ml = list{}
	case "pgdown":
		m.rt.sel.move(rows, n, rows)
		m.rt.ml = list{}
	case "home":
		m.rt.sel.move(-n, n, rows)
		m.rt.ml = list{}
	case "end":
		m.rt.sel.move(n, n, rows)
		m.rt.ml = list{}
	case "enter", "right", "l":
		if n > 0 {
			m.rt.focus = 1
		}
	case "n":
		m.dlg = m.formDialog(m.T("tui_route_new"), m.T("tui_route_name_hint"), []string{m.T("tui_route_name")}, nil, nil,
			func(m Model, v []string) (Model, tea.Cmd) {
				name := strings.TrimSpace(v[0])
				if msg := m.routeNameErr(name, -1); msg != "" {
					return m.say("bad", msg)
				}
				rs := copyRoutes(m.curRoutes())
				rs = append(rs, rroute{name: name, mode: "fallback"})
				m = m.editRoutes(rs)
				m.rt.sel.cur = len(rs) - 1
				m.rt.ml = list{}
				m.rt.fix(m)
				return m, nil
			})
	case "e":
		sel, ok := m.selectedRoute()
		if !ok {
			return m, nil
		}
		idx := m.rt.sel.cur
		m.dlg = m.formDialog(m.T("tui_route_rename"), m.T("tui_route_name_hint"), []string{m.T("tui_route_name")}, nil, []string{sel.name},
			func(m Model, v []string) (Model, tea.Cmd) {
				name := strings.TrimSpace(v[0])
				if msg := m.routeNameErr(name, idx); msg != "" {
					return m.say("bad", msg)
				}
				if name == sel.name {
					return m, nil
				}
				ren := map[string]string{}
				for k, v := range m.rt.renames {
					ren[k] = v
				}
				origin := sel.name
				for k, v := range ren {
					if v == sel.name {
						origin = k
					}
				}
				ren[origin] = name
				rs := copyRoutes(m.curRoutes())
				rs[idx].name = name
				m = m.editRoutes(rs)
				if m.rt.hasDraft {
					m.rt.renames = ren
				}
				return m, nil
			})
	case "d":
		sel, ok := m.selectedRoute()
		if !ok {
			return m, nil
		}
		idx := m.rt.sel.cur
		m.dlg = m.confirmDialog(sel.name, m.T("confirm_delete_route"), func(m Model) (Model, tea.Cmd) {
			rs := copyRoutes(m.curRoutes())
			rs = append(rs[:idx], rs[idx+1:]...)
			m = m.editRoutes(rs)
			m.rt.ml = list{}
			m.rt.fix(m)
			return m, nil
		})
	case "o":
		sel, ok := m.selectedRoute()
		if !ok {
			return m, nil
		}
		next := routeModes[0]
		for i, md := range routeModes {
			if md == normMode(sel.mode) {
				next = routeModes[(i+1)%len(routeModes)]
			}
		}
		rs := copyRoutes(routes)
		rs[m.rt.sel.cur].mode = next
		m = m.editRoutes(rs)
	case "F":
		if _, ok := m.selectedRoute(); !ok {
			return m, nil
		}
		rs := copyRoutes(routes)
		rs[m.rt.sel.cur].freeOnly = !rs[m.rt.sel.cur].freeOnly
		m = m.editRoutes(rs)
	}
	return m, nil
}

func (m Model) routingModelsKey(k string, routes []rroute, rows int) (Model, tea.Cmd) {
	if m.rt.sel.cur >= len(routes) {
		m.rt.focus = 0
		return m, nil
	}
	idx := m.rt.sel.cur
	sel := routes[idx]
	n := len(sel.models)
	cur := m.rt.ml.cur
	swap := func(a, b int) Model {
		rs := copyRoutes(routes)
		rs[idx].models[a], rs[idx].models[b] = rs[idx].models[b], rs[idx].models[a]
		m = m.editRoutes(rs)
		m.rt.ml.cur = b
		m.rt.fix(m)
		return m
	}
	switch k {
	case "up", "k":
		m.rt.ml.move(-1, n, rows)
	case "down", "j":
		m.rt.ml.move(1, n, rows)
	case "pgup":
		m.rt.ml.move(-rows, n, rows)
	case "pgdown":
		m.rt.ml.move(rows, n, rows)
	case "home":
		m.rt.ml.move(-n, n, rows)
	case "end":
		m.rt.ml.move(n, n, rows)
	case "esc", "left", "h":
		m.rt.focus = 0
	case "shift+up", "K":
		if cur > 0 && cur < n {
			m = swap(cur, cur-1)
		}
	case "shift+down", "J":
		if cur >= 0 && cur < n-1 {
			m = swap(cur, cur+1)
		}
	case "d":
		if cur >= 0 && cur < n {
			rs := copyRoutes(routes)
			rs[idx].models = append(rs[idx].models[:cur], rs[idx].models[cur+1:]...)
			m = m.editRoutes(rs)
			m.rt.fix(m)
		}
	case "x":
		if cur >= 0 && cur < n {
			id := sel.models[cur]
			m.dlg = m.confirmDialog(id, m.T("tui_hide_confirm", id), func(m Model) (Model, tea.Cmd) {
				return m.provModelAction("hide", id)
			})
		}
	case "a":
		items := m.modelCandidates(sel.models)
		m.dlg = m.pickerDialog(m.T("tui_add_model"), items, m.T("tui_no_candidates"), func(m Model, it pickItem) (Model, tea.Cmd) {
			rs := copyRoutes(m.curRoutes())
			if idx >= len(rs) {
				return m, nil
			}
			rs[idx].models = append(rs[idx].models, it.key)
			m = m.editRoutes(rs)
			m.rt.ml.cur = len(rs[idx].models) - 1
			m.rt.fix(m)
			return m, nil
		})
	}
	return m, nil
}
