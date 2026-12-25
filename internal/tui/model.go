package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/tekinaltun/llm-router/internal/cli"
	"github.com/tekinaltun/llm-router/internal/edition"
)

type tab int

const (
	tabDash tab = iota
	tabKeys
	tabProviders
	tabRouting
	tabRequests
	tabSettings
	tabQuota
	numTabs
)

var tabKeysI18n = [numTabs]string{"tui_tab_dash", "tui_tab_keys", "tui_tab_providers", "tui_tab_routing", "tui_tab_requests", "tui_tab_settings", "tui_tab_quota"}

const (
	minW, minH = 80, 24
	hdrRows    = 2 // başlık çubuğu + sekme çubuğu
	ftrRows    = 2 // ipucu satırı + durum satırı
)

// Options, arayüzün kurulum girdileridir.
type Options struct {
	API         API
	Version     string
	BaseURL     string
	ConfigPath  string
	DataDir     string
	Cwd         string // yedek dosyasının varsayılan klasörü (boşsa yalnız dosya adı)
	LoginMethod string
	Lang        string
	LangFixed   bool
	Me          cli.Me
	Color       bool
	Debounce    time.Duration // 0 = 300 ms
	Now         func() time.Time
}

// flash, durum satırındaki geçici iletidir.
type flash struct {
	kind string // ok | warn | bad
	text string
	seq  int
}

// Model, arayüzün tüm durumudur.
type Model struct {
	ctx context.Context
	api API
	opt Options
	tr  cli.Translator
	st  sty
	now func() time.Time
	// tick, zaman gecikmeli ileti üretir (varsayılan tea.Tick; testler değiştirir).
	tick func(d time.Duration, f func(time.Time) tea.Msg) tea.Cmd

	w, h int
	tab  tab
	dlg  *dialog
	fl   flash

	connected   bool
	sessionLost bool
	langFixed   bool
	quitting    bool

	// yenileme: olaylar 300 ms birleştirilir; uçuştaki istek bitince bekleyen varsa bir kez daha
	debounce time.Duration
	pending  bool
	inflight int
	again    bool

	// veri kümeleri (sekmeler arasında paylaşılır)
	ov      cli.Overview
	hasOv   bool
	people  []cli.Person
	hasPpl  bool
	provs   []cli.ProviderView
	hasProv bool
	models  []cli.Model
	hasMod  bool
	rinfo   cli.RoutingInfo
	hasRt   bool
	reqs    []cli.RequestRecord
	hasReq  bool
	me      cli.Me
	share   cli.SharingStatus
	hasSet  bool

	// sekme arayüz durumları
	dash  dashUI
	keys  keysUI
	prov  provUI
	rt    routeUI
	rq    reqUI
	set   setUI
	quota quotaUI
}

// New, ilk modeli kurar.
func New(ctx context.Context, o Options) Model {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Debounce <= 0 {
		o.Debounce = 300 * time.Millisecond
	}
	m := Model{ctx: ctx, api: o.API, opt: o, tr: cli.NewTranslator(o.Lang), st: sty{color: o.Color}, now: o.Now,
		w: minW, h: minH, connected: true, langFixed: o.LangFixed, debounce: o.Debounce, me: o.Me, tick: tea.Tick}
	m.dash.kind = "requests"
	m.rq.filter = newInput("", false)
	m.prov.filter = newInput("", false)
	if o.Me.SetupRequired { // ilk kurulum: parola belirleme formu açılışta gelir
		m.dlg = m.setupDialog()
	}
	return m
}

// T, etkin dilde metin verir.
func (m Model) T(key string, a ...any) string { return m.tr.T(key, a...) }

// TB, "tarayıcıya gönderme" ipuçları için: sunucu CLI paketiyse (tarayıcı arayüzü
// yok) anahtarın "_cli" karşılığını verir; değilse anahtarın kendisini.
func (m Model) TB(key string, a ...any) string {
	if m.me.Edition == edition.CLI {
		return m.tr.T(key+"_cli", a...)
	}
	return m.tr.T(key, a...)
}

// --- iletiler -------------------------------------------------------------

type (
	ovMsg struct {
		v   cli.Overview
		err error
	}
	peopleMsg struct {
		v   []cli.Person
		err error
	}
	provsMsg struct {
		v   []cli.ProviderView
		err error
	}
	modelsMsg struct {
		v   []cli.Model
		err error
	}
	routingMsg struct {
		v   cli.RoutingInfo
		err error
	}
	reqsMsg struct {
		v   []cli.RequestRecord
		err error
	}
	meMsg struct {
		v   cli.Me
		err error
	}
	sharingMsg struct {
		v   cli.SharingStatus
		err error
	}
	detailMsg struct {
		v   cli.RequestDetail
		err error
	}
	refreshTick struct{}
	expireMsg   struct{ seq int }

	// streamMsg: olay akışının durumu. reconnected true ise kopuktan sonra yeniden bağlanıldı.
	streamMsg struct {
		connected   bool
		reconnected bool
		lost        bool // oturum yenilenemedi
		err         error
	}
	// eventMsg: akıştan gelen bir olay.
	eventMsg struct {
		typ  string
		data json.RawMessage
	}
	// actMsg: bir eylemin sonucu (ok/uyarı/hata metni, açılacak pencere, yenileme).
	actMsg struct {
		ok, warn string
		err      error
		dlg      *dialog
		reload   bool
		then     func(Model) Model // yalnız başarıda uygulanır
		after    tea.Cmd           // yalnız başarıda çalışır (örn. tea.Quit)
	}
)

// --- komut yardımcıları -----------------------------------------------------

func (m Model) call(timeout time.Duration, f func(ctx context.Context) tea.Msg) tea.Cmd {
	parent := m.ctx
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, timeout)
		defer cancel()
		return f(ctx)
	}
}

const rpcTimeout = 60 * time.Second

// act, bir API eylemini çalıştırıp sonucunu actMsg olarak döndüren komuttur.
func (m Model) act(f func(ctx context.Context) actMsg) tea.Cmd {
	return m.call(rpcTimeout, func(ctx context.Context) tea.Msg { return f(ctx) })
}

// fetchCmds, sekmenin ihtiyaç duyduğu verileri çeken komutlardır.
func (m Model) fetchCmds(t tab) []tea.Cmd {
	api := m.api
	c := func(f func(ctx context.Context) tea.Msg) tea.Cmd { return m.call(rpcTimeout, f) }
	ov := c(func(ctx context.Context) tea.Msg { v, err := api.Overview(ctx); return ovMsg{v, err} })
	pr := c(func(ctx context.Context) tea.Msg { v, err := api.Providers(ctx); return provsMsg{v, err} })
	md := c(func(ctx context.Context) tea.Msg { v, err := api.Models(ctx); return modelsMsg{v, err} })
	rt := c(func(ctx context.Context) tea.Msg { v, err := api.Routing(ctx); return routingMsg{v, err} })
	switch t {
	case tabDash:
		return []tea.Cmd{ov, pr, md}
	case tabKeys:
		return []tea.Cmd{c(func(ctx context.Context) tea.Msg { v, err := api.People(ctx); return peopleMsg{v, err} })}
	case tabProviders:
		return []tea.Cmd{ov, pr, md} // ov: bekletilen modeller
	case tabRouting:
		return []tea.Cmd{rt, md, pr}
	case tabRequests:
		return []tea.Cmd{c(func(ctx context.Context) tea.Msg {
			v, err := api.Requests(ctx, cli.RequestQuery{Limit: reqFetchLimit})
			return reqsMsg{v, err}
		})}
	case tabSettings:
		return []tea.Cmd{
			c(func(ctx context.Context) tea.Msg { v, err := api.Me(ctx); return meMsg{v, err} }),
			rt,
			c(func(ctx context.Context) tea.Msg { v, err := api.Sharing(ctx); return sharingMsg{v, err} }),
		}
	case tabQuota:
		return []tea.Cmd{c(func(ctx context.Context) tea.Msg {
			v, err := api.Quotas(ctx, false)
			return quotaMsg{v: v, err: err}
		})}
	}
	return nil
}

// refresh, görünen sekmenin verisini yeniden çeker.
func (m Model) refresh() (Model, tea.Cmd) {
	cmds := m.fetchCmds(m.tab)
	m.inflight += len(cmds)
	return m, tea.Batch(cmds...)
}

// scheduleRefresh, olay patlamalarını birleştirir: ilk olay bir sayaç kurar, sayaç
// dolana dek gelenler aynı yenilemeye katılır.
func (m Model) scheduleRefresh() (Model, tea.Cmd) {
	if m.pending {
		return m, nil
	}
	m.pending = true
	return m, m.tick(m.debounce, func(time.Time) tea.Msg { return refreshTick{} })
}

// dataDone, bir veri iletisi işlenince çağrılır: uçuştaki sayacı düşürür; bekleyen
// yenileme varsa bir kez daha başlatır.
func (m Model) dataDone(err error) (Model, tea.Cmd) {
	if m.inflight > 0 {
		m.inflight--
	}
	var cmds []tea.Cmd
	if err != nil {
		var cmd tea.Cmd
		m, cmd = m.onErr(err, false)
		cmds = append(cmds, cmd)
	} else if !m.sessionLost {
		m.connected = true
	}
	if m.inflight == 0 && m.again {
		m.again = false
		var cmd tea.Cmd
		m, cmd = m.refresh()
		cmds = append(cmds, cmd)
	}
	return m, tea.Batch(cmds...)
}

// onErr, bir hatayı sınıflar: bağlantı hatası "yeniden bağlanıyor", giriş hatası
// "oturum düştü"; diğerleri durum satırına kırmızı yazılır (user: kullanıcı eylemi).
func (m Model) onErr(err error, user bool) (Model, tea.Cmd) {
	var ce *cli.ConnError
	var le *cli.LoginError
	switch {
	case errors.As(err, &le):
		m.sessionLost = true
		m.connected = false
		return m, nil
	case errors.As(err, &ce):
		m.connected = false
		if !user {
			return m, nil
		}
	case errors.Is(err, context.Canceled):
		return m, nil
	}
	return m.say("bad", errText(err))
}

func errText(err error) string {
	var ae *cli.APIError
	if errors.As(err, &ae) {
		return ae.Message
	}
	var ce *cli.ConnError
	if errors.As(err, &ce) {
		return err.Error()
	}
	return err.Error()
}

// say, durum satırına ileti yazar ve süresi dolunca silecek sayacı kurar.
func (m Model) say(kind, text string) (Model, tea.Cmd) {
	m.fl = flash{kind: kind, text: text, seq: m.fl.seq + 1}
	seq := m.fl.seq
	return m, m.tick(8*time.Second, func(time.Time) tea.Msg { return expireMsg{seq} })
}

// --- ana işlev ----------------------------------------------------------------

// Init, ilk veri yüklemesini başlatır.
func (m Model) Init() tea.Cmd {
	_, cmd := m.refresh()
	return cmd
}

// Update, tea.Model arayüzüdür.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	nm, cmd := m.update(msg)
	return nm, cmd
}

func (m Model) update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		return m.relayout(), nil
	case tea.KeyPressMsg:
		return m.onKey(msg)
	case tea.PasteMsg:
		return m.onPaste(msg)
	case tea.MouseClickMsg:
		return m.onClick(msg)
	case tea.MouseWheelMsg:
		return m.onWheel(msg)
	case refreshTick:
		m.pending = false
		if m.inflight > 0 {
			m.again = true
			return m, nil
		}
		return m.refresh()
	case expireMsg:
		if msg.seq == m.fl.seq {
			m.fl = flash{seq: m.fl.seq}
		}
		return m, nil
	case streamMsg:
		return m.onStream(msg)
	case eventMsg:
		return m.onEvent(msg)
	case actMsg:
		return m.onAct(msg)
	case detailMsg:
		if msg.err != nil {
			return m.onErr(msg.err, true)
		}
		m.dlg = m.requestDialog(msg.v)
		return m, nil

	case ovMsg:
		if msg.err == nil {
			m.ov, m.hasOv = msg.v, true
			if !m.langFixed && (msg.v.Language == "tr" || msg.v.Language == "en") && msg.v.Language != m.tr.Lang() {
				m.tr = cli.NewTranslator(msg.v.Language)
			}
			m.dash.fix(m)
		}
		return m.dataDone(msg.err)
	case peopleMsg:
		if msg.err == nil {
			m.people, m.hasPpl = orderPeople(msg.v), true
			m.keys.l.fix(len(m.people), m.keysRows())
		}
		return m.dataDone(msg.err)
	case provsMsg:
		if msg.err == nil {
			m.provs, m.hasProv = msg.v, true
			m.prov.fix(m)
		}
		return m.dataDone(msg.err)
	case modelsMsg:
		if msg.err == nil {
			m.models, m.hasMod = msg.v, true
			m.prov.fix(m)
		}
		return m.dataDone(msg.err)
	case routingMsg:
		if msg.err == nil {
			m = m.onRouting(msg.v)
		}
		return m.dataDone(msg.err)
	case reqsMsg:
		if msg.err == nil {
			m.reqs, m.hasReq = msg.v, true
			m.rq.pending = nil
			m.rq.l.fix(len(m.rqView()), m.rqRows())
		}
		return m.dataDone(msg.err)
	case meMsg:
		if msg.err == nil {
			m.me = msg.v
			if !m.langFixed && (msg.v.Language == "tr" || msg.v.Language == "en") && msg.v.Language != m.tr.Lang() {
				m.tr = cli.NewTranslator(msg.v.Language)
			}
		}
		return m.dataDone(msg.err)
	case sharingMsg:
		if msg.err == nil {
			m.share, m.hasSet = msg.v, true
		}
		return m.dataDone(msg.err)
	case quotaMsg:
		return m.onQuota(msg)
	}
	return m, nil
}

// onAct, bir eylemin sonucunu işler.
func (m Model) onAct(a actMsg) (Model, tea.Cmd) {
	var cmds []tea.Cmd
	if a.then != nil && a.err == nil {
		m = a.then(m)
	}
	if a.dlg != nil && a.err == nil {
		m.dlg = a.dlg
	}
	switch {
	case a.err != nil:
		var cmd tea.Cmd
		m, cmd = m.onErr(a.err, true)
		cmds = append(cmds, cmd)
	case a.warn != "":
		var cmd tea.Cmd
		m, cmd = m.say("warn", a.warn)
		cmds = append(cmds, cmd)
	case a.ok != "":
		var cmd tea.Cmd
		m, cmd = m.say("ok", a.ok)
		cmds = append(cmds, cmd)
	}
	if a.after != nil && a.err == nil {
		cmds = append(cmds, a.after)
	}
	if a.reload || a.err != nil {
		var cmd tea.Cmd
		m, cmd = m.refresh()
		cmds = append(cmds, cmd)
	}
	return m, tea.Batch(cmds...)
}

// onStream, olay akışının durumunu işler.
func (m Model) onStream(s streamMsg) (Model, tea.Cmd) {
	if s.lost {
		m.sessionLost, m.connected = true, false
		return m, nil
	}
	m.connected = s.connected
	if s.connected && s.reconnected {
		return m.scheduleRefresh()
	}
	return m, nil
}

// onEvent, sunucu olaylarını işler: request/config/health/people görünen sekmenin
// verisini (birleştirilmiş) yeniler. İstekler sekmesinde request olayı listeye
// canlı eklenir (yeniden çekilmez).
func (m Model) onEvent(e eventMsg) (Model, tea.Cmd) {
	// Kota sorgusu dış kaynaklara gidebilir: her istek olayında yinelenmez.
	if m.tab == tabQuota && e.typ != "config" {
		return m, nil
	}
	switch e.typ {
	case "request":
		if m.tab == tabRequests {
			var rec cli.RequestRecord
			if json.Unmarshal(e.data, &rec) == nil && rec.ID != "" {
				return m.rqLive(rec), nil
			}
		}
		return m.scheduleRefresh()
	case "config", "health", "people":
		return m.scheduleRefresh()
	}
	return m, nil
}

// relayout, boyut değişince imleç/kaydırma konumlarını düzeltir.
func (m Model) relayout() Model {
	m.keys.l.fix(len(m.people), m.keysRows())
	m.rq.l.fix(len(m.rqView()), m.rqRows())
	m.prov.fix(m)
	m.dash.fix(m)
	m = m.quotaScroll(0)
	return m
}

func (m Model) bodyH() int { return max(0, m.h-hdrRows-ftrRows) }

func (m Model) tooSmall() bool { return m.w < minW || m.h < minH }

// orderPeople, master'ı başa alır (web'deki gibi), diğerlerinin sırasını korur.
func orderPeople(in []cli.Person) []cli.Person {
	out := make([]cli.Person, 0, len(in))
	for _, p := range in {
		if p.ID == "master" {
			out = append(out, p)
		}
	}
	for _, p := range in {
		if p.ID != "master" {
			out = append(out, p)
		}
	}
	return out
}

func (m Model) hasTime(t time.Time) bool { return t.Year() > 2000 }

// fmtTS, zamanı yerel saatte kısa yazar (bugünse yalnız saat).
func (m Model) fmtTS(t time.Time) string {
	if !m.hasTime(t) {
		return "-"
	}
	lt, now := t.Local(), m.now().Local()
	if lt.Year() == now.Year() && lt.YearDay() == now.YearDay() {
		return lt.Format("15:04:05")
	}
	return lt.Format("01-02 15:04")
}

func joinNonEmpty(sep string, parts ...string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, sep)
}

func nz(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func itoa(n int) string { return fmt.Sprint(n) }
