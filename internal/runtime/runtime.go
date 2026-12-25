package runtime

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tekinaltun/llm-router/internal/admin"
	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/guard"
	"github.com/tekinaltun/llm-router/internal/proxy"
	"github.com/tekinaltun/llm-router/internal/state"
)

type listenerSpec struct {
	name            string
	addr            string
	gate            *guard.Gate
	handler         http.Handler
	certFile        string
	keyFile         string
	requireIdentity bool
	source          string
}

type running struct {
	spec listenerSpec
	srv  *http.Server
	ln   net.Listener
}

// quotaLoop: kota döngüsü yalnız gerçek sunucuda çalışır. Testlerde kapalıdır:
// her yapılandırmaya etkin bir claudecode sağlayıcısı eklenir ve döngü gerçek
// ~/.claude girişiyle dışarıya istek atardı.
var quotaLoop = !testing.Testing()

type Runtime struct {
	App   *state.App
	Proxy *proxy.Proxy
	Admin *admin.Server

	mu      sync.Mutex
	running map[string]*running
	closed  bool

	autoOffTimer *time.Timer
	stopQuota    context.CancelFunc // mu ile korunur
}

func New(app *state.App) *Runtime {
	return &Runtime{App: app, Proxy: proxy.New(app), running: map[string]*running{}}
}

func (r *Runtime) Start() error {
	specs, err := r.desired()
	if err != nil {
		return err
	}
	r.mu.Lock()
	for _, spec := range specs {
		if err := r.startLocked(spec); err != nil {
			// Paylaşım dinleyicisi (port çakışması vb.) yönetim ekranını
			// düşürmesin; hata arayüzde gösterilir.
			if spec.name == "api-lan" || spec.name == "api-tunnel" {
				log.Printf("listener %s could not start: %v", spec.name, err)
				r.App.SetShareErr(err.Error())
				continue
			}
			// Önceden açılan dinleyiciler açık kalmasın.
			for name, x := range r.running {
				_ = x.srv.Close()
				_ = x.ln.Close()
				delete(r.running, name)
			}
			r.mu.Unlock()
			return err
		}
	}
	if quotaLoop {
		ctx, cancel := context.WithCancel(context.Background())
		r.stopQuota = cancel
		r.Admin.StartQuota(ctx)
	}
	r.mu.Unlock()
	r.App.SetConfigHook(func(c *config.Config) error { return r.Apply() })
	r.resetAutoOff()
	return nil
}

func loopbackHosts(port int) []string {
	return []string{
		fmt.Sprintf("127.0.0.1:%d", port),
		fmt.Sprintf("localhost:%d", port),
		fmt.Sprintf("[::1]:%d", port),
		"127.0.0.1", "localhost", "[::1]",
	}
}

func loopbackOrigins(port int, scheme string) []string {
	return []string{
		fmt.Sprintf("%s://127.0.0.1:%d", scheme, port),
		fmt.Sprintf("%s://localhost:%d", scheme, port),
		fmt.Sprintf("%s://[::1]:%d", scheme, port),
	}
}

func hostVariants(host string, port int) (hosts, origins []string) {
	hosts = []string{host, fmt.Sprintf("%s:%d", host, port)}
	for _, scheme := range []string{"http", "https"} {
		origins = append(origins, fmt.Sprintf("%s://%s", scheme, host), fmt.Sprintf("%s://%s:%d", scheme, host, port))
	}
	return
}

func (r *Runtime) desired() ([]listenerSpec, error) {
	cfg := r.App.Config()
	var specs []listenerSpec

	// Admin: loopback only, separate port, its own gate.
	adminPort := cfg.AdminPort
	ag, err := guard.NewGate(loopbackHosts(adminPort), loopbackOrigins(adminPort, "http"), nil, true)
	if err != nil {
		return nil, err
	}
	// Tek bir admin.Server ve tek zamanlayıcı yaşatılır; yeni kapı Apply
	// içinde SetGate ile verilir.
	r.mu.Lock()
	if r.Admin == nil {
		r.Admin = admin.New(r.App, ag)
	}
	adm := r.Admin
	r.mu.Unlock()
	specs = append(specs, listenerSpec{name: "admin", addr: fmt.Sprintf("%s:%d", cfg.AdminHost, adminPort),
		gate: ag, handler: adm.Handler(), source: "admin"})

	// Owner API: loopback only, no key required.
	apiHosts, apiOrigins := loopbackHosts(cfg.APIPort), loopbackOrigins(cfg.APIPort, "http")
	lg, err := guard.NewGate(apiHosts, apiOrigins, nil, false)
	if err != nil {
		return nil, err
	}
	specs = append(specs, listenerSpec{name: "api-loopback", addr: fmt.Sprintf("%s:%d", cfg.APIHost, cfg.APIPort),
		gate: lg, handler: r.Proxy.APIHandler(false, "loopback"), source: "loopback"})

	if cfg.Sharing.Mode == "network" {
		spec, err := r.lanSpec(cfg)
		if err != nil {
			// Paylaşım kurulamadı diye yönetim ekranını ve yerel API'yi
			// kapatmayız: kullanıcı hatayı görüp arayüzden düzeltebilmeli.
			log.Printf("sharing listener skipped: %v", err)
			r.App.SetShareErr(err.Error())
		} else {
			specs = append(specs, spec)
			r.App.SetShareErr("")
		}
	}

	if cfg.Sharing.Mode == "internet" {
		spec, err := r.tunnelSpec(cfg)
		if err != nil {
			log.Printf("tunnel listener skipped: %v", err)
			r.App.SetShareErr(err.Error())
		} else {
			specs = append(specs, spec)
			r.App.SetShareErr("")
		}
	}
	return specs, nil
}

// lanSpec, yerel ağ paylaşım dinleyicisini hazırlar. Arayüz çözülemezse
// (Wi-Fi kapalı, ad değişmiş, VPN) hata döner; çağıran bunu ölümcül saymaz.
func (r *Runtime) lanSpec(cfg *config.Config) (listenerSpec, error) {
	ip, subnet, err := interfaceIP(cfg.Sharing.Interface)
	if err != nil {
		return listenerSpec{}, err
	}
	if ip == "" {
		return listenerSpec{}, errors.New("sharing interface has no IPv4 address")
	}
	scheme := "http"
	if cfg.Sharing.TLSEnabled {
		scheme = "https"
	}
	hosts := append([]string{}, loopbackHosts(cfg.APIPort)...)
	origins := append([]string{}, loopbackOrigins(cfg.APIPort, scheme)...)
	h, o := hostVariants(ip, cfg.APIPort)
	hosts = append(hosts, h...)
	origins = append(origins, o...)
	if hn, _ := os.Hostname(); hn != "" {
		h, o := hostVariants(hn, cfg.APIPort)
		hosts = append(hosts, h...)
		origins = append(origins, o...)
	}
	for _, ph := range cfg.Sharing.PublicHosts {
		h, o := hostVariants(ph, cfg.APIPort)
		hosts = append(hosts, h...)
		origins = append(origins, o...)
	}
	cidrs := cfg.Sharing.AllowedCIDRs
	if len(cidrs) == 0 && subnet != "" {
		cidrs = []string{subnet}
	}
	g, err := guard.NewGate(hosts, origins, cidrs, false)
	if err != nil {
		return listenerSpec{}, err
	}
	return listenerSpec{name: "api-lan", addr: fmt.Sprintf("%s:%d", ip, cfg.APIPort), gate: g,
		handler: r.Proxy.APIHandler(true, "network"), source: "network",
		certFile: cfg.Sharing.TLSCertFile, keyFile: cfg.Sharing.TLSKeyFile}, nil
}

// tunnelSpec, internet tüneli dinleyicisini hazırlar.
func (r *Runtime) tunnelSpec(cfg *config.Config) (listenerSpec, error) {
	hosts := append([]string{}, loopbackHosts(cfg.Sharing.Tunnel.ListenerPort)...)
	origins := append([]string{}, loopbackOrigins(cfg.Sharing.Tunnel.ListenerPort, "http")...)
	if cfg.Sharing.Tunnel.PublicHost != "" {
		h, _ := hostVariants(cfg.Sharing.Tunnel.PublicHost, 443)
		hosts = append(hosts, h...)
		hosts = append(hosts, cfg.Sharing.Tunnel.PublicHost)
		origins = append(origins, "https://"+cfg.Sharing.Tunnel.PublicHost, "http://"+cfg.Sharing.Tunnel.PublicHost)
	}
	for _, ph := range cfg.Sharing.PublicHosts {
		hosts = append(hosts, ph)
		origins = append(origins, "https://"+ph, "http://"+ph)
	}
	g, err := guard.NewGate(hosts, origins, nil, true)
	if err != nil {
		return listenerSpec{}, err
	}
	addr := fmt.Sprintf("127.0.0.1:%d", cfg.Sharing.Tunnel.ListenerPort)
	if cfg.Sharing.Tunnel.ListenerPort == 0 {
		addr = "127.0.0.1:8799"
	}
	return listenerSpec{name: "api-tunnel", addr: addr, gate: g,
		handler: r.Proxy.APIHandler(true, "internet"), source: "internet",
		requireIdentity: cfg.Sharing.Tunnel.RequireIdentity}, nil
}

func interfaceIP(name string) (string, string, error) {
	if name == "" {
		return "", "", errors.New("network interface is empty")
	}
	ifc, err := net.InterfaceByName(name)
	if err != nil {
		return "", "", err
	}
	addrs, err := ifc.Addrs()
	if err != nil {
		return "", "", err
	}
	for _, a := range addrs {
		if ipnet, ok := a.(*net.IPNet); ok && ipnet.IP.To4() != nil {
			ones, _ := ipnet.Mask.Size()
			return ipnet.IP.String(), fmt.Sprintf("%s/%d", ipnet.IP.Mask(ipnet.Mask).String(), ones), nil
		}
	}
	return "", "", errors.New("interface has no IPv4 address")
}

func (r *Runtime) fingerprint(s listenerSpec) string {
	hosts := make([]string, 0, len(s.gate.AllowedHosts))
	for k := range s.gate.AllowedHosts {
		hosts = append(hosts, k)
	}
	origins := make([]string, 0, len(s.gate.AllowedOrigins))
	for k := range s.gate.AllowedOrigins {
		origins = append(origins, k)
	}
	sort.Strings(hosts)
	sort.Strings(origins)
	nets := make([]string, 0, len(s.gate.AllowedNets))
	for _, n := range s.gate.AllowedNets {
		nets = append(nets, n.String())
	}
	sort.Strings(nets)
	b, _ := json.Marshal([]any{s.addr, s.certFile, s.keyFile, s.requireIdentity, hosts, origins, nets, s.gate.RequireLocal})
	return string(b)
}

func (r *Runtime) Apply() error {
	specs, err := r.desired()
	if err != nil {
		r.App.Share.KillAll()
		return err
	}
	if r.App.Config().Sharing.Mode != "off" {
		active, _ := r.App.Store.CountPeople(false)
		if active == 0 {
			r.App.Share.KillAll()
			return errors.New("sharing refused: no active person key (H2)")
		}
	}
	// Yönetim kapısı yeni porta göre yenilenir; dinleyiciler açılamazsa
	// eski kapıya dönülür ki geri gelen eski dinleyici 421 vermesin.
	var oldGate *guard.Gate
	for _, sp := range specs {
		if sp.name == "admin" {
			oldGate = r.Admin.Gate()
			r.Admin.SetGate(sp.gate)
		}
	}
	if err := r.applySpecs(specs); err != nil {
		if oldGate != nil {
			r.Admin.SetGate(oldGate)
		}
		return err
	}
	return nil
}

// applySpecs, verilen dinleyici kümesini çalışır hâle getirir. Yönetim ekranı
// veya yerel API açılamazsa kapatılan dinleyicilere geri döner, böylece
// çakışan bir port yedeği içe aktarıldığında arayüz erişilemez kalmaz.
func (r *Runtime) applySpecs(specs []listenerSpec) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil
	}
	want := map[string]listenerSpec{}
	for _, s := range specs {
		want[s.name] = s
	}
	// Değişecek/kapanacak dinleyicileri önce yalnız işaretle: yeni portlar
	// açılamazsa eski dinleyicilere geri dönebilmek için referansları sakla.
	var stopping []*running
	for name, cur := range r.running {
		next, ok := want[name]
		if !ok || r.fingerprint(cur.spec) != r.fingerprint(next) {
			stopping = append(stopping, cur)
		}
	}
	for _, cur := range stopping {
		// Yalnız yeni bağlantı kabulünü durdur; açık bağlantılar (bu isteği
		// işleyen dâhil) cevabını gönderebilsin. Aksi hâlde uygulama, kendi
		// yanıtını taşıyan bağlantıyı kapatır ve tarayıcı "Failed to fetch"
		// görür.
		if cur.ln != nil {
			_ = cur.ln.Close()
		}
		delete(r.running, cur.spec.name)
		log.Printf("listener closed: %s (%s)", cur.spec.name, cur.spec.addr)
		go retireServer(cur.srv)
	}
	// Paylaşım dinleyicisi kurulamazsa yalnız o düşer; yönetim ekranı açık
	// kalır ki kullanıcı arayüzden nedeni görüp düzeltebilsin.
	var firstErr error
	for _, s := range specs {
		if _, ok := r.running[s.name]; ok {
			continue
		}
		if err := r.startLocked(s); err != nil {
			log.Printf("listener %s could not start: %v", s.name, err)
			if s.name == "api-lan" || s.name == "api-tunnel" {
				r.App.SetShareErr(err.Error())
			}
			if (s.name == "admin" || s.name == "api-loopback") && firstErr == nil {
				firstErr = err
			}
			continue
		}
	}
	if firstErr != nil {
		// Yönetim ekranı veya yerel API açılamadı: yeni portlara geçiş
		// başarısız. Eski dinleyicileri geri getir ki kullanıcı arayüze
		// erişmeye devam etsin ("Failed to fetch" olmasın).
		r.restoreLocked(stopping)
		return firstErr
	}
	if r.App.Config().Sharing.Mode == "off" {
		r.App.Share.KillAll()
	} else {
		r.App.Share.SetOpen(true)
	}
	r.resetAutoOffLocked()
	return nil
}

// restoreLocked, Apply sırasında kapatılmış dinleyicileri yeniden açar.
// Yalnız hata yolunda çağrılır; yeni portlar çakıştığında eski çalışan
// yapılandırma geri gelir.
func (r *Runtime) restoreLocked(stopped []*running) {
	for _, cur := range stopped {
		if _, ok := r.running[cur.spec.name]; ok {
			continue
		}
		if err := r.startLocked(cur.spec); err != nil {
			log.Printf("listener %s could not be restored on %s: %v", cur.spec.name, cur.spec.addr, err)
			continue
		}
		log.Printf("listener %s restored on %s", cur.spec.name, cur.spec.addr)
	}
}

// retireServer, kapanan dinleyicinin sürmekte olan isteklerini bitirmesine
// kısa bir süre tanır, sonra sunucuyu kapatır. Bağlantıyı hemen kesmek
// işlenmekte olan yanıtı (port değiştiren yapılandırma isteği gibi) yok eder.
func retireServer(srv *http.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		_ = srv.Close()
	}
}

func (r *Runtime) startLocked(s listenerSpec) error {
	base := s.handler
	handler := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if err := s.gate.Check(req); err != nil {
			if ge, ok := err.(*guard.GateError); ok {
				http.Error(w, ge.Msg, ge.Status)
			} else {
				http.Error(w, "forbidden", 403)
			}
			return
		}
		if s.gate.CORS(w, req) {
			return
		}
		if s.requireIdentity && !hasTunnelIdentity(req, r.App.Config().Sharing.Tunnel.Provider) {
			http.Error(w, "tunnel identity header missing", http.StatusUnauthorized)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if strings.HasPrefix(req.URL.Path, "/v1") {
			w.Header().Set("Cache-Control", "no-store")
		}
		start := time.Now()
		rec := &statusWriter{ResponseWriter: w, status: 200}
		// Bir panic, yanıtsız kapanan bağlantı ("Failed to fetch") yerine
		// okunabilir bir 500'e dönüşür; süreç ayakta kalır.
		defer func() {
			if p := recover(); p != nil {
				log.Printf("panic on %s %s: %v\n%s", req.Method, req.URL.Path, p, debug.Stack())
				if !rec.written {
					w.Header().Set("Content-Type", "application/json; charset=utf-8")
					w.WriteHeader(500)
					_ = json.NewEncoder(w).Encode(map[string]any{
						"error": map[string]any{"message": "internal error", "type": "api_error", "code": "internal"},
					})
				}
			}
		}()
		base.ServeHTTP(rec, req)
		if req.URL.Path != "/healthz" {
			log.Printf("%s %s %s %d %s", s.name, req.Method, req.URL.Path, rec.status, time.Since(start).Round(time.Millisecond))
		}
	})
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    64 << 10,
		BaseContext:       func(net.Listener) context.Context { return context.Background() },
	}
	var ln net.Listener
	var err error
	if s.certFile != "" && s.keyFile != "" {
		cert, e := tls.LoadX509KeyPair(s.certFile, s.keyFile)
		if e != nil {
			return fmt.Errorf("tls %s: %w", s.name, e)
		}
		ln, err = tls.Listen("tcp", s.addr, &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}})
	} else {
		ln, err = net.Listen("tcp", s.addr)
	}
	if err != nil {
		return fmt.Errorf("listen %s (%s): %w", s.name, s.addr, err)
	}
	r.running[s.name] = &running{spec: s, srv: srv, ln: ln}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("listener %s stopped: %v", s.name, err)
		}
	}()
	log.Printf("listener %s on %s", s.name, s.addr)
	return nil
}

// hasTunnelIdentity, yalnız yapılandırılmış tünel sağlayıcısının kimlik
// başlığına bakar; başka başlıklar sayılmaz.
func hasTunnelIdentity(r *http.Request, provider string) bool {
	h := proxy.IdentityHeader(provider)
	return h != "" && strings.TrimSpace(r.Header.Get(h)) != ""
}

func (r *Runtime) resetAutoOff() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.resetAutoOffLocked()
}

func (r *Runtime) resetAutoOffLocked() {
	if r.autoOffTimer != nil {
		r.autoOffTimer.Stop()
		r.autoOffTimer = nil
	}
	cfg := r.App.Config()
	if cfg.Sharing.Mode == "off" || cfg.Sharing.AutoOffMinutes <= 0 {
		return
	}
	d := time.Duration(cfg.Sharing.AutoOffMinutes) * time.Minute
	r.autoOffTimer = time.AfterFunc(d, func() {
		log.Printf("sharing auto-off after %s", d)
		r.App.Share.KillAll()
		_ = r.App.Update(func(c *config.Config) error { c.Sharing.Mode = "off"; return nil })
		r.App.Store.Audit("system", "sharing_auto_off", d.String())
	})
}

func (r *Runtime) Close() {
	r.mu.Lock()
	r.closed = true
	if r.autoOffTimer != nil {
		r.autoOffTimer.Stop()
	}
	if r.stopQuota != nil {
		r.stopQuota()
	}
	if r.Admin != nil {
		r.Admin.Close()
	}
	for name, x := range r.running {
		_ = x.srv.Close()
		delete(r.running, name)
	}
	r.mu.Unlock()
}

func (r *Runtime) Addresses() map[string]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[string]string{}
	for name, x := range r.running {
		out[name] = x.spec.addr
	}
	return out
}

type statusWriter struct {
	http.ResponseWriter
	status  int
	written bool
}

func (w *statusWriter) WriteHeader(code int) {
	if !w.written {
		w.status = code
		w.written = true
	}
	w.ResponseWriter.WriteHeader(code)
}
func (w *statusWriter) Write(b []byte) (int, error) {
	if !w.written {
		w.written = true
	}
	return w.ResponseWriter.Write(b)
}
func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// TunnelInfo detects a local Tailscale daemon without making any network calls.
func TunnelInfo() string {
	out, err := exec.Command("tailscale", "status", "--json").Output()
	if err != nil {
		return ""
	}
	var st struct {
		Self struct {
			DNSName      string   `json:"DNSName"`
			TailscaleIPs []string `json:"TailscaleIPs"`
		} `json:"Self"`
	}
	if json.Unmarshal(out, &st) != nil {
		return ""
	}
	name := strings.TrimSuffix(st.Self.DNSName, ".")
	if name != "" {
		return name
	}
	if len(st.Self.TailscaleIPs) > 0 {
		return st.Self.TailscaleIPs[0]
	}
	return ""
}
