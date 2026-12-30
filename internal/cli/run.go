package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/tekinaltun/llm-router/internal/cli/chart"
	"github.com/tekinaltun/llm-router/internal/config"
)

// Çıkış kodları.
const (
	ExitOK          = 0
	ExitError       = 1 // komut / API hatası
	ExitUsage       = 2 // kullanım hatası
	ExitUnreachable = 3 // sunucuya ulaşılamadı
	ExitLogin       = 4 // giriş başarısız
)

// Env, Run'ın dış dünyayla tüm temas noktasıdır; testler gerçek terminal olmadan
// sürebilsin diye bunlar dışarıdan verilir.
type Env struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	Getenv func(string) string

	StdinIsTerminal  bool // true ise parola/onay istemleri sorulabilir
	StdoutIsTerminal bool // true ise renk ve tablo genişliği sınırı kullanılır
	Width            int  // terminal genişliği (0 = bilinmiyor)

	// ReadPassword, ekoya yazmadan parola okur (istem metni stderr'e yazılmış olmalı).
	// nil ise ve terminal varsa Run bir hata verir.
	ReadPassword func() (string, error)

	// TUI, `llm-router tui` için tam ekran arayüzü çalıştırır (cmd/llm-router verir;
	// nil ise komut "kullanılamıyor" der). Dönen hata Run'ın hata çıktısına gider.
	TUI func(ctx context.Context, p TUIParams) error

	HTTPClient *http.Client // nil ise varsayılan
	Version    string
	Now        func() time.Time // nil ise time.Now
}

func (e Env) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func (e Env) getenv(k string) string {
	if e.Getenv != nil {
		return e.Getenv(k)
	}
	return ""
}

// usageError, kullanım hatasıdır (çıkış kodu 2).
type usageError struct{ msg string }

func (e *usageError) Error() string { return e.msg }

func usagef(format string, a ...any) error { return &usageError{msg: fmt.Sprintf(format, a...)} }

// cmdError, çeviriye hazır bir komut hatasıdır (çıkış kodu 1).
type cmdError struct{ msg string }

func (e *cmdError) Error() string { return e.msg }

// opts, her komutta geçerli genel bayraklardır.
type opts struct {
	config, data, url, lang string
	json, yes, help         bool
}

// bayrak tabloları: ad → değer alıyor mu
var (
	globalFlags = map[string]bool{"config": true, "data": true, "data-dir": true, "url": true, "lang": true,
		"json": false, "yes": false, "y": false, "help": false, "h": false}
	extraFlags = map[string]bool{"days": true, "metric": true, "limit": true, "errors": false,
		"provider": true, "all": false, "reset": false, "hidden": false, "name": true, "clear": false, "refresh": false,
		"replace": false}
)

// HasCommand, argümanlarda (genel bayraklar atlanınca) bir komut adı olup
// olmadığını söyler. main bunu sunucu/CLI ayrımı için kullanır.
func HasCommand(args []string) bool {
	_, ok := commandIndex(args)
	return ok
}

// commandIndex, ilk bayrak-olmayan (ve bayrak değeri olmayan) argümanın dizinini verir.
func commandIndex(args []string) (int, bool) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			if i+1 < len(args) {
				return i + 1, true
			}
			return 0, false
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			name := strings.TrimLeft(a, "-")
			if strings.Contains(name, "=") {
				continue
			}
			if takes, ok := globalFlags[name]; ok && takes {
				i++
			}
			continue
		}
		return i, true
	}
	return 0, false
}

// parsed, ayrıştırılmış komut satırıdır.
type parsed struct {
	cmd string
	pos []string          // komut adından sonraki bayrak-olmayan argümanlar
	fl  map[string]string // komuta özgü bayraklar ("true" = verilmiş mantıksal bayrak)
	o   opts
}

func parseArgs(args []string) (parsed, error) {
	p := parsed{fl: map[string]string{}}
	ci, ok := commandIndex(args)
	if !ok {
		return p, usagef("no command")
	}
	p.cmd = args[ci]
	onlyPos := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if i == ci {
			continue
		}
		if onlyPos || !strings.HasPrefix(a, "-") || a == "-" {
			p.pos = append(p.pos, a)
			continue
		}
		if a == "--" {
			onlyPos = true
			continue
		}
		name := strings.TrimLeft(a, "-")
		val, hasVal := "", false
		if k := strings.IndexByte(name, '='); k >= 0 {
			name, val, hasVal = name[:k], name[k+1:], true
		}
		// "data": komuttan önce klasör, `api` komutundan sonra istek gövdesi.
		target := "global"
		takes, isGlobal := globalFlags[name]
		if name == "data" && i > ci && p.cmd == "api" {
			takes, isGlobal, target = true, false, "extra"
		} else if !isGlobal {
			t, isExtra := extraFlags[name]
			if !isExtra {
				return p, usagef("unknown flag: %s", a)
			}
			takes, target = t, "extra"
		}
		if takes && !hasVal {
			if i+1 >= len(args) {
				return p, usagef("flag needs a value: %s", a)
			}
			i++
			val = args[i]
		} else if !takes && hasVal {
			if val != "true" && val != "false" {
				return p, usagef("flag takes no value: %s", a)
			}
		}
		if !takes && !hasVal {
			val = "true"
		}
		if target == "extra" {
			p.fl[name] = val
			continue
		}
		on := val != "false"
		switch name {
		case "config":
			p.o.config = val
		case "data", "data-dir":
			p.o.data = val
		case "url":
			p.o.url = val
		case "lang":
			p.o.lang = val
		case "json":
			p.o.json = on
		case "yes", "y":
			p.o.yes = on
		case "help", "h":
			p.o.help = on
		}
	}
	return p, nil
}

// run, tek bir komut çalıştırmasının bağlamıdır.
type run struct {
	env   Env
	o     opts
	fl    map[string]string
	pos   []string
	cmd   string
	style chart.Style
	tr    Translator
	out   io.Writer
	errw  io.Writer
	in    *bufio.Reader

	langFixed bool // --lang verildi; sunucu dili ezmez
	base      string
	dataDir   string
	cfgPath   string
	cl        *Client
	auth      *Authenticator
	me        Me
}

// T, etkin dilde metni verir.
func (r *run) T(key string, a ...any) string { return r.tr.T(key, a...) }

func (r *run) printf(format string, a ...any) { fmt.Fprintf(r.out, format, a...) }
func (r *run) println(a ...any)               { fmt.Fprintln(r.out, a...) }
func (r *run) warnf(format string, a ...any)  { fmt.Fprintf(r.errw, format, a...) }

// width, grafikler için kullanılacak genişliktir.
func (r *run) width() int {
	w := r.env.Width
	if w <= 0 {
		w = 80
	}
	if w > 140 {
		w = 140
	}
	return w
}

// tableWidth: yalnız terminalde tablolar genişliğe sığdırılır; boru hattında kesilmez.
func (r *run) tableWidth() int {
	if r.env.StdoutIsTerminal && r.env.Width > 0 {
		return r.env.Width
	}
	return 0
}

func (r *run) table(headers []string, rows [][]string, aligns ...chart.Align) {
	t := chart.Table{Headers: headers, Rows: rows, Aligns: aligns, MaxWidth: r.tableWidth(), Style: r.style}
	for _, l := range t.Render() {
		r.println(l)
	}
}

// printJSON, değeri girintili JSON olarak yazar.
func (r *run) printJSON(v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	r.println(string(b))
	return nil
}

// dump, GET yanıtının ham JSON'unu girintili yazar (--json okuma yolları).
func (r *run) dump(ctx context.Context, path string) error {
	c, err := r.client(ctx)
	if err != nil {
		return err
	}
	status, _, data, err := c.DoRaw(ctx, "GET", path, nil)
	if err != nil {
		return err
	}
	if status >= 400 {
		return parseAPIError(status, data)
	}
	var buf bytes.Buffer
	if json.Indent(&buf, data, "", "  ") != nil {
		buf.Reset()
		buf.Write(data)
	}
	r.println(strings.TrimRight(buf.String(), "\n"))
	return nil
}

// confirm, yıkıcı işlem için onay alır: --yes ise sormaz; terminal yoksa --yes ister.
func (r *run) confirm(prompt string) error {
	if r.o.yes {
		return nil
	}
	if !r.env.StdinIsTerminal {
		return usagef("%s", r.T("err_confirm_needed"))
	}
	fmt.Fprintf(r.errw, "%s [y/N] ", prompt)
	line, _ := r.in.ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes", "e", "evet":
		return nil
	}
	return &cmdError{msg: r.T("err_cancelled")}
}

// secret, bir parolayı/anahtarı gizli okur: terminalde ekosuz istem, değilse stdin'in tamamı.
func (r *run) secret(prompt string) (string, error) {
	if r.env.StdinIsTerminal {
		if r.env.ReadPassword == nil {
			return "", usagef("%s", r.T("err_no_terminal"))
		}
		fmt.Fprint(r.errw, prompt+": ")
		s, err := r.env.ReadPassword()
		fmt.Fprintln(r.errw)
		return s, err
	}
	b, err := io.ReadAll(io.LimitReader(r.in, 1<<20))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

// --- sunucuyu bulma ve bağlanma -------------------------------------------------

// DefaultConfigPath ve DefaultDataDir, sunucuyla aynı varsayılanlardır.
func DefaultConfigPath(getenv func(string) string) string {
	if x := getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "llm-router", "config.json")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "llm-router", "config.json")
}

func DefaultDataDir(getenv func(string) string) string {
	if x := getenv("XDG_DATA_HOME"); x != "" {
		return filepath.Join(x, "llm-router")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "llm-router")
}

// localConfig, yapılandırma dosyasından okunan (salt okunur) değerlerdir.
type localConfig struct {
	AdminHost string `json:"admin_host"`
	AdminPort int    `json:"admin_port"`
	Language  string `json:"language"`
}

// readLocalConfig dosyayı yalnız okur (config.Load göç sırasında dosyaya yazabilir).
// Dosya yoksa ya da bozuksa varsayılanlar kullanılır.
func readLocalConfig(path string) localConfig {
	def := config.Default()
	lc := localConfig{AdminHost: def.AdminHost, AdminPort: def.AdminPort}
	if b, err := os.ReadFile(path); err == nil {
		var x localConfig
		if json.Unmarshal(b, &x) == nil {
			if x.AdminHost != "" {
				lc.AdminHost = x.AdminHost
			}
			if x.AdminPort > 0 {
				lc.AdminPort = x.AdminPort
			}
			lc.Language = x.Language
		}
	}
	return lc
}

func adminURL(host string, port int) string {
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		host = "[" + host + "]"
	}
	return "http://" + host + ":" + strconv.Itoa(port)
}

// setup, yapılandırmadan taban adresi ve veri klasörünü çözer (ağa dokunmaz).
func (r *run) setup() {
	r.cfgPath = r.o.config
	if r.cfgPath == "" {
		r.cfgPath = DefaultConfigPath(r.env.getenv)
	}
	r.dataDir = r.o.data
	if r.dataDir == "" {
		r.dataDir = DefaultDataDir(r.env.getenv)
	}
	lc := readLocalConfig(r.cfgPath)
	if r.o.url != "" {
		r.base = strings.TrimRight(r.o.url, "/")
	} else {
		r.base = adminURL(lc.AdminHost, lc.AdminPort)
	}
	if !r.langFixed && (lc.Language == "tr" || lc.Language == "en") {
		r.tr = NewTranslator(lc.Language)
	}
	hc := r.env.HTTPClient
	if hc == nil {
		hc = &http.Client{}
	}
	r.cl = NewClient(r.base, hc)
	r.auth = &Authenticator{
		BaseURL:      r.base,
		DataDir:      r.dataDir,
		UseTokenFile: r.o.url == "",
		Getenv:       r.env.getenv,
		Cache:        &SessionCache{Path: filepath.Join(r.dataDir, sessionFileName), Now: r.env.now},
		Warn:         func(m string) { r.warnf("%s\n", m) },
	}
	if r.env.StdinIsTerminal && r.env.ReadPassword != nil {
		r.auth.PromptPassword = func() (string, error) {
			fmt.Fprint(r.errw, r.T("prompt_admin_password")+": ")
			s, err := r.env.ReadPassword()
			fmt.Fprintln(r.errw)
			return s, err
		}
	}
	r.cl.Reauth = func(ctx context.Context) error { return r.auth.Login(ctx, r.cl, true) }
}

// client, oturum açmış istemciyi verir (ilk çağrıda bağlanır, /me ile dili alır).
func (r *run) client(ctx context.Context) (*Client, error) {
	if r.me.Authenticated {
		return r.cl, nil
	}
	if err := r.auth.Login(ctx, r.cl, false); err != nil {
		return nil, err
	}
	me, err := r.cl.Me(ctx)
	if err != nil {
		return nil, err
	}
	r.me = me
	if !r.langFixed && (me.Language == "tr" || me.Language == "en") {
		r.tr = NewTranslator(me.Language)
	}
	return r.cl, nil
}

// Run, CLI'yi çalıştırır ve çıkış kodunu döndürür. args, program adı OLMADAN
// komut satırı argümanlarıdır (örn. {"keys","add","ev"}).
func Run(args []string, env Env) int {
	if env.Stdout == nil {
		env.Stdout = io.Discard
	}
	if env.Stderr == nil {
		env.Stderr = io.Discard
	}
	if env.Stdin == nil {
		env.Stdin = strings.NewReader("")
	}
	r := &run{env: env, out: env.Stdout, errw: env.Stderr, in: bufio.NewReader(env.Stdin),
		style: chart.NewStyle(env.StdoutIsTerminal, env.getenv), tr: NewTranslator(langFromEnv(env.getenv))}

	p, err := parseArgs(args)
	if err != nil {
		return r.fail(err)
	}
	r.cmd, r.pos, r.fl, r.o = p.cmd, p.pos, p.fl, p.o
	if r.o.lang != "" {
		if r.o.lang != "tr" && r.o.lang != "en" {
			return r.fail(usagef("--lang must be tr or en"))
		}
		r.tr, r.langFixed = NewTranslator(r.o.lang), true
	}
	r.setup()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return r.fail(r.dispatch(ctx))
}

// langFromEnv, sunucuya bağlanmadan önceki varsayılan dil: LANG/LC_ALL "tr…" ise tr, değilse en.
func langFromEnv(getenv func(string) string) string {
	if getenv == nil {
		return "en"
	}
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := getenv(k); v != "" {
			if strings.HasPrefix(strings.ToLower(v), "tr") {
				return "tr"
			}
			return "en"
		}
	}
	return "en"
}

// fail, hatayı kullanıcıya yazar ve çıkış koduna çevirir (nil → 0).
func (r *run) fail(err error) int {
	if err == nil {
		return ExitOK
	}
	var (
		ue *usageError
		ce *ConnError
		le *LoginError
		ae *APIError
	)
	switch {
	case errors.As(err, &ue):
		r.warnf("%s: %s\n%s\n", r.T("err_usage"), ue.msg, r.T("err_try_help"))
		return ExitUsage
	case errors.As(err, &ce):
		r.warnf("%s\n", r.T("err_unreachable", r.base))
		return ExitUnreachable
	case errors.As(err, &le):
		r.warnf("%s: %s\n", r.T("err_login"), le.Msg)
		return ExitLogin
	case errors.As(err, &ae):
		r.warnf("%s: %s\n", r.T("err_error"), ae.Message)
		if ae.Status == 429 {
			if n := int(Num(ae.Data["retry_after"])); n > 0 {
				r.warnf("%s\n", r.T("err_retry_after", n))
			}
		}
		return ExitError
	case errors.Is(err, context.Canceled):
		return 130
	}
	r.warnf("%s: %s\n", r.T("err_error"), err.Error())
	return ExitError
}

// dispatch, komut adına göre işleyiciyi çağırır.
func (r *run) dispatch(ctx context.Context) error {
	if r.o.help && r.cmd != "help" {
		return r.help(r.cmd)
	}
	switch r.cmd {
	case "help":
		topic := ""
		if len(r.pos) > 0 {
			topic = r.pos[0]
		}
		return r.help(topic)
	case "version":
		r.println(r.env.Version)
		return nil
	case "status":
		return r.cmdStatus(ctx)
	case "usage":
		return r.cmdUsage(ctx)
	case "quota":
		return r.cmdQuota(ctx)
	case "keys":
		return r.cmdKeys(ctx)
	case "providers":
		return r.cmdProviders(ctx)
	case "models":
		return r.cmdModels(ctx)
	case "routes":
		return r.cmdRoutes(ctx)
	case "requests":
		return r.cmdRequests(ctx)
	case "settings":
		return r.cmdSettings(ctx)
	case "sharing":
		return r.cmdSharing(ctx)
	case "backup":
		return r.cmdBackup(ctx)
	case "password":
		return r.cmdPassword(ctx)
	case "login":
		return r.cmdLogin(ctx)
	case "logout":
		return r.cmdLogout(ctx)
	case "api":
		return r.cmdAPI(ctx)
	case "tui":
		return r.cmdTUI(ctx)
	}
	return usagef("%s", r.T("err_unknown_command", r.cmd))
}

// need, en az n konumsal argüman ister.
func (r *run) need(n int, usage string) error {
	if len(r.pos) < n {
		return usagef("%s", usage)
	}
	return nil
}

// intFlag, tamsayı bayrağını okur (yoksa def).
func (r *run) intFlag(name string, def int) (int, error) {
	v, ok := r.fl[name]
	if !ok {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		return 0, usagef("--%s must be a positive integer", name)
	}
	return n, nil
}
