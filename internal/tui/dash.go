package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/tekinaltun/llm-router/internal/cli"
	"github.com/tekinaltun/llm-router/internal/cli/chart"
)

// dashUI, panonun (Basit pano) arayüz durumudur.
type dashUI struct {
	kind string // requests | tokens | errors
	cur  int    // son istekler tablosundaki imleç
	off  int    // sayfa kaydırması
}

var dashKinds = []string{"requests", "tokens", "errors"}

// dashLay, panonun yerleşimidir: üstte sabit dikkat satırları, ortada kaydırılan
// sayfa, altta sabit durum şeridi.
type dashLay struct {
	pinTop    []string
	scroll    []string
	pinBot    string
	viewH     int
	recentTop int // kaydırılan sayfada son istekler tablosunun ilk veri satırı
	nRecent   int
}

func (d *dashUI) fix(m Model) {
	lay := m.dashLayout()
	d.cur = clamp(d.cur, 0, lay.nRecent-1)
	d.off = clamp(d.off, 0, max(0, len(lay.scroll)-lay.viewH))
}

// follow, imleç satırı görünür kalsın diye sayfayı kaydırır.
func (d *dashUI) follow(lay dashLay) {
	if lay.nRecent == 0 {
		return
	}
	line := lay.recentTop + d.cur
	if line < d.off {
		d.off = line
	}
	if line >= d.off+lay.viewH {
		d.off = line - lay.viewH + 1
	}
	d.off = clamp(d.off, 0, max(0, len(lay.scroll)-lay.viewH))
}

// localKinds: tek başına "çalışan sağlayıcı" sayılmayan yerel sağlayıcı türleri (basic.js ile aynı).
var localKinds = map[string]bool{"lmstudio": true, "claudecode": true, "custom": true}

// providerConfigured: basic.js providerIsConfigured ile aynı.
func providerConfigured(pv cli.ProviderView) bool {
	if pv.BaseURL() == "" {
		return false
	}
	if pv.AuthNone() || pv.KeyPresent {
		return true
	}
	return pv.Kind() == "custom"
}

// provState: off | nokey | problem | ready (basic.js providerState ile aynı).
func provState(pv cli.ProviderView, problems map[string]bool) string {
	switch {
	case !pv.Enabled():
		return "off"
	case !pv.AuthNone() && !pv.KeyPresent:
		return "nokey"
	case problems[pv.ID()]:
		return "problem"
	}
	return "ready"
}

// providerProblems: bir modeli geçici devre dışı (üst üste hata soğuması) olan sağlayıcılar.
func (m Model) providerProblems() map[string]bool {
	modelProv := map[string]string{}
	for _, md := range m.models {
		modelProv[md.ID()] = md.ProviderID()
	}
	set := map[string]bool{}
	now := m.now()
	for _, h := range m.ov.Health {
		if h.DisabledUntil.After(now) {
			id := modelProv[h.ModelID]
			if id == "" {
				id = strings.SplitN(h.ModelID, "/", 2)[0]
			}
			set[id] = true
		}
	}
	return set
}

type attn struct{ cls, text string }

// attention, paintAttention ile aynı koşullardır.
func (m Model) attention() []attn {
	if !m.hasOv {
		return nil
	}
	var out []attn
	if m.ov.SharingError != "" {
		out = append(out, attn{"bad", m.T("tui_att_sharing") + ": " + m.ov.SharingError})
	}
	if m.hasProv {
		ready, usableKey := 0, false
		for _, pv := range m.provs {
			if providerConfigured(pv) && provState(pv, nil) == "ready" {
				ready++
				if !localKinds[pv.Kind()] {
					usableKey = true
				}
			}
		}
		usable := usableKey || (ready > 0 && m.ov.Month.OK > 0)
		if !usable {
			out = append(out, attn{"warn", m.T("tui_att_no_provider")})
		}
		if probs := m.providerProblems(); len(probs) > 0 {
			var names []string
			for _, pv := range m.provs {
				if probs[pv.ID()] {
					names = append(names, pv.Name())
				}
			}
			sort.Strings(names)
			txt := strings.Join(names, ", ")
			if len(names) > 4 {
				txt = strings.Join(names[:4], ", ") + "…"
			}
			out = append(out, attn{"warn", m.T("tui_att_health") + ": " + txt})
		}
	}
	return out
}

func (m Model) metricVals(pts []cli.DayPoint) []float64 {
	v := make([]float64, len(pts))
	for i, p := range pts {
		switch m.dash.kind {
		case "tokens":
			v[i] = float64(p.Tokens)
		case "errors":
			v[i] = float64(p.Errors)
		default:
			v[i] = float64(p.Requests)
		}
	}
	return v
}

func statVal(kind string, s cli.StatRow) float64 {
	switch kind {
	case "tokens":
		return float64(s.Tokens)
	case "errors":
		return float64(s.Errors)
	}
	return float64(s.Requests)
}

// chartBlock, bir başlık ve çubuk grafikten oluşan blok çizer.
func (m Model) chartBlock(title string, pts []cli.DayPoint, w, height int, dayLabels bool) []string {
	vals := m.metricVals(pts)
	var total, peak float64
	labels := make([]string, len(pts))
	for i, v := range vals {
		total += v
		if v > peak {
			peak = v
		}
		labels[i] = pts[i].Day
		if dayLabels && len(labels[i]) >= 10 {
			labels[i] = labels[i][5:]
		}
	}
	head := m.st.Bold(title) + m.st.Dim(" · "+m.T("tui_total_peak", chart.Compact(total), chart.Compact(peak)))
	if dw(head) > w { // dar sütunda yalnız başlık
		head = m.st.Bold(title)
	}
	out := []string{head}
	lines := chart.BarChart(chart.BarChartOptions{Values: vals, Labels: labels, Height: height, Width: w, Style: m.st.chart()})
	if len(lines) == 0 {
		out = append(out, m.st.Dim(m.T("no_data")))
		return out
	}
	return append(out, lines...)
}

type tile struct{ label, value, sub string }

func (m Model) tiles() []tile {
	ov := m.ov
	t, mo := ov.Today, ov.Month
	okRate := "—"
	if t.Requests > 0 {
		okRate = fmt.Sprintf("%.1f%%", float64(t.OK)/float64(t.Requests)*100)
	}
	return []tile{
		{m.T("tui_t_today_req"), chart.Count(t.Requests), m.T("tui_t_done", chart.Count(t.OK))},
		{m.T("tui_t_today_tok"), chart.Tokens(t.Tokens), m.T("tui_t_cache_read", chart.Tokens(t.CacheRead))},
		{m.T("tui_t_success"), okRate, m.T("tui_t_errors", chart.Count(t.Errors))},
		{m.T("tui_t_avg"), chart.DurationMS(int64(t.AvgMS)), m.T("tui_t_done", chart.Count(t.OK))},
		{m.T("tui_t_cache"), chart.Percent(ov.CacheRatio), m.T("tui_t_samples", chart.Count(ov.CacheSamples))},
		{m.T("tui_t_month_req"), chart.Count(mo.Requests), m.T("tui_t_errors", chart.Count(mo.Errors))},
		{m.T("tui_t_month_tok"), chart.Tokens(mo.Tokens), m.T("tui_t_cache_read", chart.Tokens(mo.CacheRead))},
		{m.T("tui_t_keys"), itoa(ov.People), m.T("tui_t_paused", ov.PeoplePaused)},
	}
}

func (m Model) tileLines(w int) []string {
	ts := m.tiles()
	per := 4
	if w >= 150 {
		per = 8
	}
	tw := w / per
	last14 := m.ov.DailySeries
	if len(last14) > 14 {
		last14 = last14[len(last14)-14:]
	}
	spark := func(i int) string {
		if i > 2 || len(last14) == 0 {
			return ""
		}
		var v []float64
		for _, p := range last14 {
			switch i {
			case 0:
				v = append(v, float64(p.Requests))
			case 1:
				v = append(v, float64(p.Tokens))
			default:
				v = append(v, float64(p.Errors))
			}
		}
		return chart.Sparkline(v, 14)
	}
	var out []string
	for r := 0; r*per < len(ts); r++ {
		var l1, l2, l3 string
		for c := 0; c < per && r*per+c < len(ts); c++ {
			i := r*per + c
			t := ts[i]
			val := m.st.Bold(t.value)
			if sp := spark(i); sp != "" && tw-dw(t.value)-3 >= 8 {
				val += " " + m.st.Accent(cut(sp, tw-dw(t.value)-3))
			}
			l1 += pad(m.st.Dim(t.label), tw)
			l2 += pad(val, tw)
			l3 += pad(m.st.Dim(t.sub), tw)
		}
		out = append(out, l1, l2, l3)
	}
	return out
}

// cut, plain metni en çok w hücreye kısaltır (renk yok; sparkline için).
func cut(s string, w int) string {
	r := []rune(s)
	if len(r) > w {
		r = r[len(r)-w:]
	}
	return string(r)
}

func (m Model) rankBlock(title string, rows []cli.StatRow, w, n int) []string {
	sorted := append([]cli.StatRow(nil), rows...)
	sort.SliceStable(sorted, func(i, j int) bool { return statVal(m.dash.kind, sorted[i]) > statVal(m.dash.kind, sorted[j]) })
	if len(sorted) > n {
		sorted = sorted[:n]
	}
	out := []string{m.st.Bold(title)}
	var items []chart.HBarItem
	for _, s := range sorted {
		k := s.Key
		if k == "" {
			k = "-"
		}
		items = append(items, chart.HBarItem{Label: k, Value: statVal(m.dash.kind, s), Text: chart.Compact(statVal(m.dash.kind, s))})
	}
	lines := chart.HBars(items, w, m.st.chart())
	if len(lines) == 0 {
		return append(out, m.st.Dim(m.T("no_data")))
	}
	return append(out, lines...)
}

func (m Model) statusCell(q cli.RequestRecord) string {
	s := q.Status
	if q.HTTPStatus != 0 && q.Status != "ok" {
		s = fmt.Sprintf("%s %d", q.Status, q.HTTPStatus)
	}
	if q.Status == "ok" {
		return m.st.Good(s)
	}
	return m.st.Bad(s)
}

// dashLayout, panoyu verilen boyut için kurar (saf).
func (m Model) dashLayout() dashLay {
	var lay dashLay
	bh, cw := m.bodyH(), m.w-2
	if cw < 10 {
		return lay
	}
	for i, a := range m.attention() {
		if i == 2 {
			break
		}
		txt := a.text
		sym := "! "
		line := m.st.Warn(sym + txt)
		if a.cls == "bad" {
			line = m.st.Bad(sym + txt)
		}
		lay.pinTop = append(lay.pinTop, " "+line)
	}
	lay.pinBot = " " + m.statusStrip(cw)
	lay.viewH = max(1, bh-len(lay.pinTop)-1)
	if !m.hasOv {
		lay.scroll = []string{" " + m.st.Dim(m.T("tui_loading"))}
		return lay
	}
	wide := m.w >= 110
	ov := m.ov
	kindName := m.T("metric_" + m.dash.kind)
	var sc []string
	add := func(ls ...string) {
		for _, l := range ls {
			sc = append(sc, " "+l)
		}
	}
	blank := func() { sc = append(sc, "") }

	// metrik anahtarı
	var opts []string
	for _, k := range dashKinds {
		name := m.T("metric_" + k)
		if k == m.dash.kind {
			opts = append(opts, m.st.AccentBold("["+name+"]"))
		} else {
			opts = append(opts, m.st.Dim(name))
		}
	}
	add(m.st.Dim(m.T("tui_metric")+": ") + strings.Join(opts, " ") + m.st.Dim("  (m)"))

	// Önce yüksekliğe bağlı olmayan parçalar kurulur; kalan yere göre grafik çubuk
	// yüksekliği ve son istek satırı sayısı seçilir.
	tilesL := m.tileLines(cw)
	rankN := 3
	if wide {
		rankN = 4
		if lay.viewH >= 38 {
			rankN = 5
		}
	}
	var ranks []string
	if wide {
		cwid := (cw - 4) / 3
		a := m.rankBlock(m.T("tui_rank_models"), ov.ModelsMonth, cwid, rankN)
		b := m.rankBlock(m.T("tui_rank_providers"), ov.ProvidersMonth, cwid, rankN)
		c := m.rankBlock(m.T("tui_rank_keys"), ov.PersonsMonth, cw-2*cwid-4, rankN)
		ranks = side(side(a, b, cwid, 2), c, 2*cwid+2, 2)
	} else {
		ranks = append(ranks, m.rankBlock(m.T("tui_rank_models"), ov.ModelsMonth, cw, rankN)...)
		ranks = append(ranks, m.rankBlock(m.T("tui_rank_providers"), ov.ProvidersMonth, cw, rankN)...)
		ranks = append(ranks, m.rankBlock(m.T("tui_rank_keys"), ov.PersonsMonth, cw, rankN)...)
	}
	// Yükseklik kısıtlıysa (örn. 80×24) iki grafik dar ekranda da yan yana durur.
	chartsWide := wide || (cw >= 76 && lay.viewH < 30)
	chartOverhead, nCharts := 3, 1 // başlık + eksen + etiket; yan yana tek sıra
	if !chartsWide {
		chartOverhead, nCharts = 7, 2 // iki grafik alt alta + aralarında boş satır
	}
	fixed := 1 + chartOverhead + 1 + len(tilesL) + 1 + len(ranks) + 1 + 3
	avail := lay.viewH - fixed
	const minRecent = 5
	chH := clamp((avail-minRecent)/nCharts, 3, 8)

	daily := ov.DailySeries
	monthly := ov.MonthlySeries
	if chartsWide {
		lw := (cw - 3) / 2
		l := m.chartBlock(m.T("tui_daily", kindName, len(daily)), daily, lw, chH, true)
		r := m.chartBlock(m.T("tui_monthly", kindName, len(monthly)), monthly, cw-lw-3, chH, false)
		add(side(l, r, lw, 3)...)
	} else {
		add(m.chartBlock(m.T("tui_daily", kindName, len(daily)), daily, cw, chH, true)...)
		blank()
		add(m.chartBlock(m.T("tui_monthly", kindName, len(monthly)), monthly, cw, chH, false)...)
	}
	blank()
	add(tilesL...)
	blank()
	add(ranks...)
	blank()

	// son istekler: kalan yere göre
	recent := ov.Recent
	// Sığan satır sayısı (en çok 20); yer çok darsa (örn. 80×24) sayfa kaydırılır ve
	// tablo 10 satıra uzar, böylece imleç yine de gezebilir.
	rows := clamp(lay.viewH-len(sc)-3, 3, 20)
	if rows < minRecent {
		rows = 10
	}
	if len(recent) < rows {
		rows = len(recent)
	}
	lay.nRecent = rows
	add(m.st.Bold(m.T("tui_recent")) + m.st.Dim("  ("+m.T("tui_h_detail_enter")+")"))
	if rows == 0 {
		add(m.st.Dim(m.T("requests_none")))
	} else {
		var trs [][]string
		for _, q := range recent[:rows] {
			trs = append(trs, []string{m.fmtTS(q.TS), nz(q.PersonName), q.Model, m.statusCell(q),
				chart.Tokens(q.Usage.Total()), chart.DurationMS(q.DurationMS)})
		}
		tl := m.tableLines([]string{m.T("col_time"), m.T("col_key"), m.T("col_model"), m.T("col_status"), m.T("col_tokens"), m.T("col_duration")},
			trs, []chart.Align{chart.Left, chart.Left, chart.Left, chart.Left, chart.Right, chart.Right}, cw-2)
		lay.recentTop = len(sc) + 2
		for i, l := range tl {
			switch {
			case i < 2:
				add("  " + l)
			case i-2 == m.dash.cur:
				sc = append(sc, " "+m.selectRow(l, cw))
			default:
				add("  " + l)
			}
		}
	}
	lay.scroll = sc
	return lay
}

func (m Model) statusStrip(w int) string {
	if !m.hasOv {
		return ""
	}
	ov := m.ov
	share := m.T("sharing_off")
	if ov.Sharing.Mode != "" && ov.Sharing.Mode != "off" {
		st := m.T("sharing_closed")
		if ov.Sharing.Open {
			st = m.st.Warn(m.T("sharing_open"))
		}
		share = ov.Sharing.Mode + " (" + st + ")"
	}
	health := m.st.Good(m.T("tui_health_ok"))
	if n := len(m.providerProblems()); n > 0 {
		health = m.st.Warn(m.T("tui_health_n", n))
	}
	parts := []string{
		m.T("lbl_sharing") + ": " + share,
		"API " + ov.URLs["local_api"],
		m.T("lbl_keys") + ": " + m.T("keys_summary", ov.People, ov.PeoplePaused),
		health,
	}
	// dar ekranda önce API adresi atılır (sağlık durumu hep görünür kalsın)
	sep := m.st.Dim(" · ")
	if dw(strings.Join(parts, sep)) > w {
		parts = append(parts[:1], parts[2:]...)
	}
	return strings.Join(parts, sep)
}

func (m Model) dashBody() []string {
	lay := m.dashLayout()
	if m.w-2 < 10 {
		return nil
	}
	out := append([]string(nil), lay.pinTop...)
	off := clamp(m.dash.off, 0, max(0, len(lay.scroll)-lay.viewH))
	end := min(len(lay.scroll), off+lay.viewH)
	view := append([]string(nil), lay.scroll[off:end]...)
	for len(view) < lay.viewH {
		view = append(view, "")
	}
	// sayfa görünümden uzunsa sağ kenarda kaydırma çubuğu
	if n := len(lay.scroll); n > lay.viewH {
		size := max(1, lay.viewH*lay.viewH/n)
		start := off * (lay.viewH - size) / max(1, n-lay.viewH)
		for i := range view {
			bar := m.st.Dim("│")
			if i >= start && i < start+size {
				bar = m.st.Accent("█")
			}
			view[i] = pad(view[i], m.w-1) + bar
		}
	}
	out = append(out, view...)
	return append(out, lay.pinBot)
}

func (m Model) dashKey(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	lay := m.dashLayout()
	switch keyName(msg) {
	case "up", "k":
		m.dash.cur = clamp(m.dash.cur-1, 0, lay.nRecent-1)
		m.dash.follow(m.dashLayout())
	case "down", "j":
		m.dash.cur = clamp(m.dash.cur+1, 0, lay.nRecent-1)
		m.dash.follow(m.dashLayout())
	case "pgup":
		m.dash.off = clamp(m.dash.off-max(1, lay.viewH/2), 0, max(0, len(lay.scroll)-lay.viewH))
	case "pgdown":
		m.dash.off = clamp(m.dash.off+max(1, lay.viewH/2), 0, max(0, len(lay.scroll)-lay.viewH))
	case "home":
		m.dash.off = 0
	case "end":
		m.dash.off = max(0, len(lay.scroll)-lay.viewH)
	case "m":
		for i, k := range dashKinds {
			if k == m.dash.kind {
				m.dash.kind = dashKinds[(i+1)%len(dashKinds)]
				break
			}
		}
		m.dash.fix(m)
	case "enter":
		if lay.nRecent > 0 && m.dash.cur < len(m.ov.Recent) {
			return m, m.openRequest(m.ov.Recent[m.dash.cur].ID)
		}
	}
	return m, nil
}

func (m Model) dashWheel(d int) Model {
	lay := m.dashLayout()
	m.dash.off = clamp(m.dash.off+d, 0, max(0, len(lay.scroll)-lay.viewH))
	return m
}

// openRequest, istek ayrıntısını çekip pencerede gösterir.
func (m Model) openRequest(id string) tea.Cmd {
	api := m.api
	return m.call(rpcTimeout, func(ctx context.Context) tea.Msg {
		d, err := api.Request(ctx, id)
		return detailMsg{d, err}
	})
}
