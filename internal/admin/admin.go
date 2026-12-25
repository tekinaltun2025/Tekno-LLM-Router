package admin

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/edition"
	"github.com/tekinaltun/llm-router/internal/guard"
	"github.com/tekinaltun/llm-router/internal/secure"
	"github.com/tekinaltun/llm-router/internal/state"
	"github.com/tekinaltun/llm-router/internal/store"
)

type Server struct {
	App *state.App
	// gate, işleyiciler tarafından eşzamanlı okunur; yapılandırma
	// değişince SetGate ile yenilenir.
	gate atomic.Pointer[guard.Gate]

	mu        sync.Mutex
	approvals map[string]time.Time

	checkMu     sync.Mutex
	check       *modelCheckStatus
	lastCheck   time.Time
	checkCancel context.CancelFunc

	done     chan struct{}
	doneOnce sync.Once

	quotaCtx context.Context // mu ile korunur; nil = kota döngüsü çalışmıyor
}

func New(app *state.App, gate *guard.Gate) *Server {
	s := &Server{App: app, approvals: map[string]time.Time{}, done: make(chan struct{})}
	s.gate.Store(gate)
	s.lastCheck = s.loadLastCheck()
	s.registerQuotaSources()
	// Master API anahtarı her zaman hazır olsun (yoksa oluşturulur).
	_, _, _ = s.ensureMaster(false)
	go s.modelCheckScheduler()
	return s
}

// Gate, geçerli erişim kapısını döndürür.
func (s *Server) Gate() *guard.Gate { return s.gate.Load() }

// SetGate, yeni erişim kapısını eşzamanlı güvenle yerine koyar.
func (s *Server) SetGate(g *guard.Gate) { s.gate.Store(g) }

// Close, model kontrol zamanlayıcısını durdurur.
// Çalışan bir kontrol varsa iptal edilir.
func (s *Server) Close() {
	s.doneOnce.Do(func() {
		close(s.done)
		s.checkMu.Lock()
		cancel := s.checkCancel
		s.checkMu.Unlock()
		if cancel != nil {
			cancel()
		}
	})
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", s.index)
	mux.HandleFunc("GET /app.js", s.asset("app.js", "application/javascript; charset=utf-8"))
	mux.HandleFunc("GET /basic.js", s.asset("basic.js", "application/javascript; charset=utf-8"))
	mux.HandleFunc("GET /style.css", s.asset("style.css", "text/css; charset=utf-8"))
	mux.HandleFunc("GET /i18n.js", s.asset("i18n.js", "application/javascript; charset=utf-8"))
	mux.HandleFunc("GET /theme-sinyal.css", s.asset("theme-sinyal.css", "text/css; charset=utf-8"))
	mux.HandleFunc("GET /theme-prizma.css", s.asset("theme-prizma.css", "text/css; charset=utf-8"))
	mux.HandleFunc("GET /theme-picker.css", s.asset("theme-picker.css", "text/css; charset=utf-8"))
	mux.HandleFunc("GET /overview.css", s.asset("overview.css", "text/css; charset=utf-8"))
	mux.HandleFunc("GET /theme.js", s.asset("theme.js", "application/javascript; charset=utf-8"))
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })

	mux.HandleFunc("GET /admin/api/setup", s.setupStatus)
	mux.HandleFunc("POST /admin/api/setup", s.setup)
	mux.HandleFunc("POST /admin/api/login", s.login)
	mux.HandleFunc("POST /admin/api/logout", s.withAuth(s.logout, true))
	mux.HandleFunc("GET /admin/api/me", s.withAuth(s.me, false))
	mux.HandleFunc("GET /admin/api/overview", s.withAuth(s.overview, false))
	mux.HandleFunc("GET /admin/api/config", s.withAuth(s.getConfig, false))
	mux.HandleFunc("PUT /admin/api/config", s.withAuth(s.putConfig, true))
	mux.HandleFunc("GET /admin/api/config/export", s.withAuth(s.exportConfig, false))
	mux.HandleFunc("POST /admin/api/config/import", s.withAuth(s.importConfig, true))
	mux.HandleFunc("PUT /admin/api/settings", s.withAuth(s.putSettings, true))
	mux.HandleFunc("POST /admin/api/password", s.withAuth(s.changePassword, true))

	mux.HandleFunc("GET /admin/api/providers", s.withAuth(s.getProviders, false))
	mux.HandleFunc("PUT /admin/api/providers", s.withAuth(s.putProviders, true))
	mux.HandleFunc("POST /admin/api/providers/{id}/key", s.withAuth(s.putProviderKey, true))
	mux.HandleFunc("DELETE /admin/api/providers/{id}/key", s.withAuth(s.deleteProviderKey, true))
	mux.HandleFunc("POST /admin/api/providers/{id}/test", s.withAuth(s.testProvider, true))
	mux.HandleFunc("POST /admin/api/providers/{id}/discover", s.withAuth(s.discoverProviderModels, true))
	mux.HandleFunc("POST /admin/api/providers/{id}/models", s.withAuth(s.addProviderModel, true))
	mux.HandleFunc("DELETE /admin/api/providers/{id}", s.withAuth(s.deleteProvider, true))

	mux.HandleFunc("GET /admin/api/models", s.withAuth(s.getModels, false))
	mux.HandleFunc("PUT /admin/api/models", s.withAuth(s.putModels, true))
	mux.HandleFunc("POST /admin/api/models/remove", s.withAuth(s.removeCatalogModel, true))
	mux.HandleFunc("POST /admin/api/models/hide", s.withAuth(s.hideCatalogModel, true))
	mux.HandleFunc("POST /admin/api/models/unhide", s.withAuth(s.unhideCatalogModel, true))
	mux.HandleFunc("POST /admin/api/models/free", s.withAuth(s.setModelFree, true))
	mux.HandleFunc("GET /admin/api/models/check", s.withAuth(s.getModelCheck, false))
	mux.HandleFunc("POST /admin/api/models/check", s.withAuth(s.startModelCheck, true))
	mux.HandleFunc("POST /admin/api/models/check/cancel", s.withAuth(s.cancelModelCheck, true))
	mux.HandleFunc("POST /admin/api/models/check/schedule", s.withAuth(s.putModelCheckSchedule, true))
	mux.HandleFunc("POST /admin/api/pricing/research", s.withAuth(s.researchPricing, true))
	mux.HandleFunc("GET /admin/api/routing", s.withAuth(s.getRouting, false))
	mux.HandleFunc("PUT /admin/api/routing", s.withAuth(s.putRouting, true))
	mux.HandleFunc("PUT /admin/api/routing/default-tier", s.withAuth(s.putDefaultTier, true))
	mux.HandleFunc("POST /admin/api/routing/suggest", s.withAuth(s.suggestRouteModels, true))
	mux.HandleFunc("GET /admin/api/limits", s.withAuth(s.getLimits, false))
	mux.HandleFunc("GET /admin/api/quotas", s.withAuth(s.getQuotas, false))
	mux.HandleFunc("PUT /admin/api/quotas", s.withAuth(s.putQuotas, true))
	mux.HandleFunc("PUT /admin/api/quotas/settings", s.withAuth(s.putQuotaSettings, true))
	mux.HandleFunc("PUT /admin/api/limits", s.withAuth(s.putLimits, true))

	mux.HandleFunc("GET /admin/api/sharing", s.withAuth(s.getSharing, false))
	mux.HandleFunc("PUT /admin/api/sharing", s.withAuth(s.putSharing, true))
	mux.HandleFunc("POST /admin/api/sharing/kill", s.withAuth(s.killSharing, true))
	mux.HandleFunc("POST /admin/api/sharing/off", s.withAuth(s.sharingOff, true))
	mux.HandleFunc("POST /admin/api/quick-share", s.withAuth(s.quickShare, true))

	mux.HandleFunc("GET /admin/api/people", s.withAuth(s.getPeople, false))
	mux.HandleFunc("POST /admin/api/people", s.withAuth(s.postPerson, true))
	mux.HandleFunc("PUT /admin/api/people/{id}", s.withAuth(s.putPerson, true))
	mux.HandleFunc("DELETE /admin/api/people/{id}", s.withAuth(s.deletePerson, true))
	mux.HandleFunc("POST /admin/api/people/{id}/enabled", s.withAuth(s.setPersonEnabled, true))
	mux.HandleFunc("POST /admin/api/people/{id}/reset-key", s.withAuth(s.resetPersonKey, true))
	mux.HandleFunc("POST /admin/api/people/{id}/reveal-key", s.withAuth(s.revealPersonKey, true))
	mux.HandleFunc("POST /admin/api/master-key", s.withAuth(s.masterKey, true))
	mux.HandleFunc("POST /admin/api/master-key/reset", s.withAuth(s.resetMasterKey, true))

	mux.HandleFunc("GET /admin/api/invites", s.withAuth(s.getInvites, false))
	mux.HandleFunc("POST /admin/api/invites", s.withAuth(s.postInvite, true))
	mux.HandleFunc("GET /admin/api/pairings", s.withAuth(s.getPairings, false))
	mux.HandleFunc("POST /admin/api/pairings/{id}/approve", s.withAuth(s.approvePairing, true))
	mux.HandleFunc("POST /admin/api/pairings/{id}/deny", s.withAuth(s.denyPairing, true))

	mux.HandleFunc("GET /admin/api/requests", s.withAuth(s.getRequests, false))
	mux.HandleFunc("GET /admin/api/requests/{id}", s.withAuth(s.getRequest, false))
	mux.HandleFunc("GET /admin/api/requests/{id}/content", s.withAuth(s.getContent, false))
	mux.HandleFunc("GET /admin/api/stats", s.withAuth(s.getStats, false))
	mux.HandleFunc("GET /admin/api/health", s.withAuth(s.getHealth, false))
	mux.HandleFunc("DELETE /admin/api/health", s.withAuth(s.clearHealth, true))
	mux.HandleFunc("GET /admin/api/audit", s.withAuth(s.getAudit, false))
	mux.HandleFunc("GET /admin/api/events", s.withAuth(s.events, false))

	mux.HandleFunc("POST /admin/api/playground", s.withAuth(s.playground, true))

	mux.HandleFunc("GET /admin/api/rules/versions", s.withAuth(s.getRuleVersions, false))
	mux.HandleFunc("POST /admin/api/rules/import", s.withAuth(s.importRules, true))
	mux.HandleFunc("GET /admin/api/rules/export", s.withAuth(s.exportRules, false))
	mux.HandleFunc("POST /admin/api/rules/rollback/{id}", s.withAuth(s.rollbackRules, true))

	mux.HandleFunc("GET /admin/api/freebies", s.withAuth(s.getFreebies, false))
	mux.HandleFunc("POST /admin/api/freebies/scan", s.withAuth(s.scanFreebies, true))
	mux.HandleFunc("POST /admin/api/freebies/search", s.withAuth(s.searchFreebies, true))
	mux.HandleFunc("POST /admin/api/freebies/add", s.withAuth(s.addFreebies, true))
	mux.HandleFunc("POST /admin/api/freebies/{id}/add", s.withAuth(s.addFreebie, true))
	mux.HandleFunc("POST /admin/api/freebies/{id}/block", s.withAuth(s.blockFreebie, true))

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gate := s.Gate()
		if err := gate.Check(r); err != nil {
			if ge, ok := err.(*guard.GateError); ok {
				http.Error(w, ge.Msg, ge.Status)
			} else {
				http.Error(w, "forbidden", http.StatusForbidden)
			}
			return
		}
		if gate.CORS(w, r) {
			return
		}
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		if strings.HasPrefix(r.URL.Path, "/admin/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && peoplePath(r.URL.Path) {
			// Anahtar/kişi değişiklikleri yapılandırmaya yazılmaz (SQLite) ve "config"
			// olayı üretmez; başarılı olunca "people" olayı yayımlanır (TUI canlı yenilenir).
			sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
			mux.ServeHTTP(sw, r)
			if sw.status < 400 {
				s.App.Bus.Publish("people", map[string]string{"path": r.URL.Path})
			}
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// peoplePath: kişi/anahtar durumunu değiştirebilen yönetim yolları.
func peoplePath(p string) bool {
	for _, pre := range []string{"/admin/api/people", "/admin/api/master-key", "/admin/api/pairings",
		"/admin/api/invites", "/admin/api/quick-share", "/admin/api/sharing", "/admin/api/config/import"} {
		if strings.HasPrefix(p, pre) {
			return true
		}
	}
	return false
}

// statusWriter, yanıt durum kodunu yakalar.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (s *Server) asset(name, ct string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, err := fs.ReadFile(uiFS, "ui/"+name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(b)
	}
}

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if !edition.HasUI {
		// CLI sürümü: tarayıcı arayüzü gömülü değil; yönetim API'si çalışır.
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = io.WriteString(w, noUINotice)
		return
	}
	b, err := fs.ReadFile(uiFS, "ui/index.html")
	if err != nil {
		http.Error(w, "ui missing", 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(b)
}

type sessionCtx struct {
	CSRF string
}

func (s *Server) withAuth(fn func(http.ResponseWriter, *http.Request, sessionCtx), requireCSRF bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("llmr_admin")
		if err != nil || cookie.Value == "" {
			WriteJSON(w, 401, map[string]any{"error": "login required"})
			return
		}
		csrf, ok, err := s.App.Store.AdminSession(secure.HashToken(cookie.Value))
		if err != nil || !ok {
			WriteJSON(w, 401, map[string]any{"error": "session expired"})
			return
		}
		if requireCSRF {
			got := r.Header.Get("X-Admin-CSRF")
			if csrf == "" || subtle.ConstantTimeCompare([]byte(got), []byte(csrf)) != 1 {
				WriteJSON(w, 403, map[string]any{"error": "invalid CSRF token"})
				return
			}
		}
		fn(w, r, sessionCtx{CSRF: csrf})
	}
}

// verifyAdminPassword, parolayı önce yazıldığı gibi dener; tutmazsa baştaki ve
// sondaki boşluklar atılmış hâlini dener. Terminalden kopyalanan parola çoğu
// zaman satır başı boşluğu ya da satır sonuyla birlikte yapıştırılır.
func verifyAdminPassword(hash, pw string) bool {
	if secure.VerifyPassword(hash, pw) {
		return true
	}
	if t := strings.TrimSpace(pw); t != "" && t != pw {
		return secure.VerifyPassword(hash, t)
	}
	return false
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	ip := remoteIP(r)
	if banned, wait := s.App.Limiter.Banned("admin:" + ip); banned {
		WriteJSON(w, 429, map[string]any{"error": "too many attempts", "retry_after": int(wait.Seconds()) + 1})
		return
	}
	var body struct {
		Password   string `json:"password"`
		LocalToken string `json:"local_token"`
	}
	if err := decodeLimit(r, &body, 64<<10); err != nil || (body.Password == "" && body.LocalToken == "") {
		WriteJSON(w, 400, map[string]any{"error": "password required"})
		return
	}
	method := "password"
	if body.LocalToken != "" {
		// Yerel CLI jetonu (veri klasöründeki cli.token). Yanlış jeton sınırlayıcıyı
		// SAYMAZ: eskimiş bir jeton dosyası tarayıcı girişini kilitlememeli; jeton
		// 256 bit rastgele olduğundan kısıtlamanın ek bir faydası yok.
		method = "local_token"
		if !s.App.CheckLocalToken(body.LocalToken) {
			s.App.Store.Audit("admin", "login_failure", "ip="+ip+" method="+method)
			WriteJSON(w, 401, map[string]any{"error": "invalid local token"})
			return
		}
	} else {
		hash, ok, err := s.App.Store.AdminHash()
		if err != nil {
			WriteJSON(w, 500, map[string]any{"error": "admin account is not initialised"})
			return
		}
		if !ok {
			WriteJSON(w, 409, setupRequiredBody)
			return
		}
		if !verifyAdminPassword(hash, body.Password) {
			s.App.Limiter.FailAuth("admin:" + ip)
			s.App.Store.Audit("admin", "login_failure", "ip="+ip+" method="+method)
			WriteJSON(w, 401, map[string]any{"error": "wrong password"})
			return
		}
	}
	s.startSession(w, r, "login_success", method)
}

// startSession, 12 saatlik yönetim oturumu açar (çerez + CSRF) ve yanıtı yazar.
func (s *Server) startSession(w http.ResponseWriter, r *http.Request, event, method string) {
	token, err := secure.RandomToken(32)
	if err != nil {
		WriteJSON(w, 500, map[string]any{"error": "entropy error"})
		return
	}
	csrf, _ := secure.RandomToken(24)
	expires := time.Now().Add(12 * time.Hour)
	if err := s.App.Store.CreateAdminSession(secure.HashToken(token), csrf, expires); err != nil {
		WriteJSON(w, 500, map[string]any{"error": "could not create session"})
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "llmr_admin", Value: token, Path: "/", HttpOnly: true,
		Secure: isSecureRequest(r), SameSite: http.SameSiteStrictMode, Expires: expires, MaxAge: 12 * 3600})
	s.App.Store.Audit("admin", event, "ip="+remoteIP(r)+" method="+method)
	WriteJSON(w, 200, map[string]any{"ok": true, "csrf": csrf, "expires_at": expires})
}

// isSecureRequest: istek TLS üzerinden (ya da TLS sonlandıran bir önden) geldiyse oturum
// çerezine Secure bayrağı konur.
func isSecureRequest(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	if c, err := r.Cookie("llmr_admin"); err == nil {
		s.App.Store.DeleteAdminSession(secure.HashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: "llmr_admin", Value: "", Path: "/", HttpOnly: true, MaxAge: -1,
		Secure: isSecureRequest(r), SameSite: http.SameSiteStrictMode})
	WriteJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	cfg := s.App.Config()
	_, hasPw, _ := s.App.Store.AdminHash()
	WriteJSON(w, 200, map[string]any{"authenticated": true, "csrf": sc.CSRF, "version": s.App.Version, "setup_required": !hasPw,
		"language": cfg.Language, "theme": cfg.Theme, "ui_mode": cfg.UIMode, "api_base": cfg.APIBaseURL(), "admin_base": cfg.AdminBaseURL(),
		"config_path": s.App.CfgPath, "data_dir": s.App.DataDir,
		"consent_accepted": cfg.Consent.Accepted, "edition": edition.Name})
}

func (s *Server) overview(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	cfg := s.App.Config()
	day, month := dayStart(), monthStart()
	today, _ := s.App.Store.Summary(day, "")
	monthTot, _ := s.App.Store.Summary(month, "")
	ratio, total, _ := s.App.Store.CacheRatio(day)
	byProvider, _ := s.App.Store.Stats("provider", day)
	byModel, _ := s.App.Store.Stats("model", day)
	byTask, _ := s.App.Store.Stats("task", day)
	// Grafikler için: son 30 gün günlük, son 12 ay aylık.
	daily, _ := s.App.Store.DailySeries(30)
	monthly, _ := s.App.Store.MonthlySeries(12)
	providerMonth, _ := s.App.Store.Stats("provider", monthStart())
	modelMonth, _ := s.App.Store.Stats("model", monthStart())
	personMonth, _ := s.App.Store.Stats("person", monthStart())
	recent, _ := s.App.Store.ListRequests(store.RequestFilter{Limit: 40})
	health, _ := s.App.Store.ListHealth()
	people, _ := s.App.Store.CountPeople(false)
	allPeople, _ := s.App.Store.ListPeople()
	paused := 0
	for _, p := range allPeople {
		if p.Disabled {
			paused++
		}
	}
	spend, _ := s.App.Store.DailySpend(30)
	snap := s.App.Budget.Snapshot(budgetLimits(cfg))
	WriteJSON(w, 200, map[string]any{
		"version": s.App.Version, "started": s.App.Started, "language": cfg.Language,
		"today": today, "month": monthTot, "cache_ratio": ratio, "cache_samples": total,
		"by_provider": byProvider, "by_model": byModel, "by_task": byTask,
		"recent": recent, "health": health, "people": people, "people_total": len(allPeople), "people_paused": paused, "spend_series": spend,
		"daily_series": daily, "monthly_series": monthly,
		"providers_month": providerMonth, "models_month": modelMonth, "persons_month": personMonth,
		"urls":          s.connectionURLs(cfg),
		"sharing_error": s.App.ShareErr(),
		"budget":        snap, "sharing": map[string]any{"mode": cfg.Sharing.Mode, "open": s.App.Share.Open(),
			"tls": cfg.Sharing.TLSEnabled, "public_hosts": cfg.Sharing.PublicHosts},
		"savings": map[string]any{"baseline_usd": today.BaselineUSD, "actual_usd": today.CostUSD,
			"net_usd":           round6(today.BaselineUSD - today.CostUSD),
			"per_completed_job": perJob(today.CostUSD, today.OK)},
	})
}

func (s *Server) connectionURLs(cfg *config.Config) map[string]string {
	localAPI := cfg.APIBaseURL() + "/v1"
	out := map[string]string{"admin": cfg.AdminBaseURL(), "local_api": localAPI, "client_api": localAPI}
	scheme := "http"
	if cfg.Sharing.TLSEnabled {
		scheme = "https"
	}
	if cfg.Sharing.Mode == "network" && cfg.Sharing.Interface != "" {
		if ifc, err := net.InterfaceByName(cfg.Sharing.Interface); err == nil {
			if addrs, err := ifc.Addrs(); err == nil {
				for _, a := range addrs {
					if ipnet, ok := a.(*net.IPNet); ok && ipnet.IP.To4() != nil {
						out["lan_api"] = fmt.Sprintf("%s://%s:%d/v1", scheme, ipnet.IP.String(), cfg.APIPort)
						out["client_api"] = out["lan_api"]
						break
					}
				}
			}
		}
	}
	if cfg.Sharing.Mode == "internet" {
		host := cfg.Sharing.Tunnel.PublicHost
		if host == "" && len(cfg.Sharing.PublicHosts) > 0 {
			host = cfg.Sharing.PublicHosts[0]
		}
		if host != "" {
			out["public_api"] = "https://" + host + "/v1"
			out["client_api"] = out["public_api"]
		}
	}
	return out
}

func perJob(cost float64, jobs int64) float64 {
	if jobs == 0 {
		return 0
	}
	return round6(cost / float64(jobs))
}

func round6(v float64) float64 { return float64(int64(v*1e6+0.5)) / 1e6 }

func dayStart() time.Time {
	n := time.Now().UTC()
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

func monthStart() time.Time {
	n := time.Now().UTC()
	return time.Date(n.Year(), n.Month(), 1, 0, 0, 0, 0, time.UTC)
}

func (s *Server) getConfig(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	WriteJSON(w, 200, s.App.Config())
}

func (s *Server) putConfig(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var next config.Config
	if err := decode(r, &next); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	if err := next.Validate(); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	cur := s.App.Config()
	if err := s.checkProviderSet(cur, next.Providers, modeEdit); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	if err := checkConnect(next.Connect); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	norm := next.Clone()
	norm.Normalize()
	if !reflect.DeepEqual(cur.Sharing, norm.Sharing) {
		active, _ := s.App.Store.CountPeople(false)
		if err := checkSharing(norm.Sharing, active); err != nil {
			WriteJSON(w, 400, map[string]any{"error": err.Error()})
			return
		}
	}
	err := s.App.Update(func(c *config.Config) error {
		*c = next
		return nil
	})
	if err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	s.dropOrphanSecrets(cur.Providers, next.Providers)
	s.App.Store.Audit("admin", "config_replace", "")
	if providersWoken(cur.Providers, s.App.Config().Providers) {
		s.refreshQuota()
	}
	WriteJSON(w, 200, map[string]any{"ok": true})
}

func budgetLimits(cfg *config.Config) budgetLimitsType {
	return budgetLimitsType{DailyUSD: cfg.Budget.DailyUSD, MonthlyUSD: cfg.Budget.MonthlyUSD,
		PerRequestUSD: cfg.Budget.PerRequestUSD, WarnPercent: cfg.Budget.WarnPercent, Action: cfg.Budget.OverageAction}
}

type budgetLimitsType = struct {
	DailyUSD      float64
	MonthlyUSD    float64
	PerRequestUSD float64
	WarnPercent   int
	Action        string
}

// --- helpers -------------------------------------------------------------

func decode(r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(nil, r.Body, 16<<20)
	dec := json.NewDecoder(r.Body)
	dec.UseNumber()
	return dec.Decode(v)
}

func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func remoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func newID(prefix string) string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

func hashKey(k string) string { return secure.HashToken(k) }

func readLimited(r io.Reader, n int64) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r, n))
}

func parseInt(s string, def int) int {
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return n
}

func strPtr(s string) *string { return &s }

var (
	_ = fmt.Sprint
	_ = os.Getenv
	_ = errors.New
	_ = sha256.Sum256
	_ = strings.TrimSpace
)
