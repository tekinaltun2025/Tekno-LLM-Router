// Package cli, Tekno LLM Router'ın komut satırı arayüzüdür. Çalışan yönlendiricinin
// yönetim API'sini (/admin/api/*) kullanan salt bir HTTP istemcisidir: router.db'yi
// açmaz, config.json'a yazmaz. Tarayıcı ve CLI aynı arka ucu denetler.
package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/tekinaltun/llm-router/internal/config"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	cookieName  = "llmr_admin"
	csrfHeader  = "X-Admin-CSRF"
	apiPrefix   = "/admin/api"
	callTimeout = 90 * time.Second
)

// APIError, sunucunun 4xx/5xx yanıtıdır.
type APIError struct {
	Status  int
	Message string
	Data    map[string]any
}

func (e *APIError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("HTTP %d", e.Status)
	}
	return e.Message
}

// ConnError, sunucuya ulaşılamadığını bildirir (bağlantı reddedildi, zaman aşımı...).
type ConnError struct {
	URL string
	Err error
}

func (e *ConnError) Error() string { return fmt.Sprintf("cannot reach %s: %v", e.URL, e.Err) }
func (e *ConnError) Unwrap() error { return e.Err }

// Client, yönetim API'si istemcisidir. Oturum çerezi ve CSRF jetonu elle taşınır
// (çerez kavanozu yok): oturum önbelleği dosyaya yazılabilsin diye.
type Client struct {
	BaseURL string
	HTTP    *http.Client

	// Reauth, bir istek 401 alınca (oturum düştü) bir kez çağrılır; yeni oturumu
	// Client'a işlemelidir (SetSession). nil ise yeniden giriş denenmez.
	Reauth func(ctx context.Context) error

	mu     sync.RWMutex
	cookie string
	csrf   string
}

// NewClient, base adresi (örn. http://127.0.0.1:8788) için istemci üretir.
func NewClient(base string, hc *http.Client) *Client {
	if hc == nil {
		hc = &http.Client{}
	}
	return &Client{BaseURL: strings.TrimRight(base, "/"), HTTP: hc}
}

// SetSession, oturum çerezini ve CSRF jetonunu yerleştirir.
func (c *Client) SetSession(cookie, csrf string) {
	c.mu.Lock()
	c.cookie, c.csrf = cookie, csrf
	c.mu.Unlock()
}

// Session, geçerli oturum çerezini ve CSRF jetonunu verir.
func (c *Client) Session() (cookie, csrf string) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cookie, c.csrf
}

func (c *Client) once(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, rd)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	cookie, csrf := c.Session()
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: cookieName, Value: cookie})
	}
	if csrf != "" && method != http.MethodGet && method != http.MethodHead {
		req.Header.Set(csrfHeader, csrf)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return nil, cerr
		}
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, &ConnError{URL: c.BaseURL, Err: err}
	}
	return resp, nil
}

// ping, sunucuya ulaşılıp ulaşılamadığını yoklar (kimlik doğrulaması gerekmez);
// yalnız bağlantı hatası (*ConnError) döner, HTTP durumu önemsenmez.
func (c *Client) ping(ctx context.Context) error {
	pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	resp, err := c.once(pctx, http.MethodGet, apiPrefix+"/me", nil)
	if err != nil {
		if ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
			return &ConnError{URL: c.BaseURL, Err: err}
		}
		return err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	resp.Body.Close()
	return nil
}

// reauthable: bu yollarda 401 "oturum düştü" anlamına gelmez (yanlış parola,
// zaten çıkış yapılmış...), yeniden giriş denenmez.
func reauthable(path string) bool {
	switch path {
	case apiPrefix + "/login", apiPrefix + "/password", apiPrefix + "/logout", apiPrefix + "/setup":
		return false
	}
	return true
}

// send isteği yollar; 401 alırsa bir kez yeniden giriş yapıp aynı isteği tekrarlar.
func (c *Client) send(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
	resp, err := c.once(ctx, method, path, body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized && c.Reauth != nil && reauthable(path) {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if err := c.Reauth(ctx); err != nil {
			return nil, err
		}
		return c.once(ctx, method, path, body)
	}
	return resp, nil
}

func parseAPIError(status int, data []byte) *APIError {
	e := &APIError{Status: status}
	var m map[string]any
	if json.Unmarshal(data, &m) == nil {
		e.Data = m
		switch v := m["error"].(type) {
		case string:
			e.Message = v
		case map[string]any:
			e.Message = Str(v["message"])
		}
	}
	if e.Message == "" {
		e.Message = strings.TrimSpace(string(bytes.TrimSpace(data)))
		if len(e.Message) > 300 {
			e.Message = e.Message[:300]
		}
		if e.Message == "" {
			e.Message = http.StatusText(status)
		}
	}
	return e
}

func marshalBody(body any) ([]byte, error) {
	switch b := body.(type) {
	case nil:
		return nil, nil
	case []byte:
		return b, nil
	case json.RawMessage:
		return b, nil
	}
	return json.Marshal(body)
}

// DoRaw, isteği yollar ve durum kodu ile ham gövdeyi hata saymadan döndürür
// (ham `api` komutu ve indirmeler için). Yalnız taşıma hataları hata olarak gelir.
func (c *Client) DoRaw(ctx context.Context, method, path string, body []byte) (int, http.Header, []byte, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, callTimeout)
		defer cancel()
	}
	resp, err := c.send(ctx, method, path, body)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 256<<20))
	if err != nil {
		return resp.StatusCode, resp.Header, data, &ConnError{URL: c.BaseURL, Err: err}
	}
	return resp.StatusCode, resp.Header, data, nil
}

// Do, JSON isteği yapar. body: nil, []byte/RawMessage ya da JSON'a çevrilecek değer.
// out nil değilse başarılı yanıt oraya çözülür (sayılar json.Number olarak, boş
// arayüze çözülürse). 4xx/5xx → *APIError, bağlantı sorunu → *ConnError.
func (c *Client) Do(ctx context.Context, method, path string, body any, out any) error {
	b, err := marshalBody(body)
	if err != nil {
		return err
	}
	status, _, data, err := c.DoRaw(ctx, method, path, b)
	if err != nil {
		return err
	}
	if status >= 400 {
		return parseAPIError(status, data)
	}
	if out != nil && len(bytes.TrimSpace(data)) > 0 {
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber()
		if err := dec.Decode(out); err != nil {
			return fmt.Errorf("unexpected response from %s: %w", path, err)
		}
	}
	return nil
}

// --- giriş / çıkış ----------------------------------------------------------

// LoginResult, başarılı girişin oturum bilgisidir.
type LoginResult struct {
	Cookie    string
	CSRF      string
	ExpiresAt time.Time
}

func (c *Client) login(ctx context.Context, body map[string]string) (LoginResult, error) {
	b, _ := json.Marshal(body)
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, callTimeout)
		defer cancel()
	}
	resp, err := c.once(ctx, http.MethodPost, apiPrefix+"/login", b)
	if err != nil {
		return LoginResult{}, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 {
		return LoginResult{}, parseAPIError(resp.StatusCode, data)
	}
	var out struct {
		CSRF      string    `json:"csrf"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return LoginResult{}, fmt.Errorf("unexpected login response: %w", err)
	}
	res := LoginResult{CSRF: out.CSRF, ExpiresAt: out.ExpiresAt}
	for _, ck := range resp.Cookies() {
		if ck.Name == cookieName {
			res.Cookie = ck.Value
		}
	}
	if res.Cookie == "" {
		return LoginResult{}, errors.New("login response carried no session cookie")
	}
	return res, nil
}

// LoginPassword, yönetim parolasıyla oturum açar (oturumu Client'a işlemez).
func (c *Client) LoginPassword(ctx context.Context, password string) (LoginResult, error) {
	return c.login(ctx, map[string]string{"password": password})
}

// LoginToken, veri klasöründeki yerel jetonla (cli.token) oturum açar.
func (c *Client) LoginToken(ctx context.Context, token string) (LoginResult, error) {
	return c.login(ctx, map[string]string{"local_token": token})
}

// Logout, sunucudaki oturumu kapatır. Zaten düşmüş oturum (401) hata sayılmaz.
func (c *Client) Logout(ctx context.Context) error {
	err := c.Do(ctx, http.MethodPost, apiPrefix+"/logout", map[string]any{}, nil)
	var ae *APIError
	if errors.As(err, &ae) && (ae.Status == 401 || ae.Status == 403) {
		return nil
	}
	return err
}

// --- tipli yöntemler (TUI de bunları kullanacak) -----------------------------

func (c *Client) Me(ctx context.Context) (Me, error) {
	var m Me
	err := c.Do(ctx, "GET", apiPrefix+"/me", nil, &m)
	return m, err
}

func (c *Client) Overview(ctx context.Context) (Overview, error) {
	var o Overview
	err := c.Do(ctx, "GET", apiPrefix+"/overview", nil, &o)
	return o, err
}

// Config, tam yapılandırmayı ham harita olarak verir.
func (c *Client) Config(ctx context.Context) (map[string]any, error) {
	var m map[string]any
	err := c.Do(ctx, "GET", apiPrefix+"/config", nil, &m)
	return m, err
}

// Stats, gruplanmış istatistik satırlarını verir (group: provider|model|task|person|tier).
func (c *Client) Stats(ctx context.Context, group string, days int) ([]StatRow, error) {
	var out struct {
		Rows []StatRow `json:"rows"`
	}
	q := url.Values{"group": {group}, "days": {fmt.Sprint(days)}}
	err := c.Do(ctx, "GET", apiPrefix+"/stats?"+q.Encode(), nil, &out)
	return out.Rows, err
}

// --- kişiler / anahtarlar ----------------------------------------------------

func (c *Client) People(ctx context.Context) ([]Person, error) {
	var out struct {
		People []Person `json:"people"`
	}
	err := c.Do(ctx, "GET", apiPrefix+"/people", nil, &out)
	return out.People, err
}

// CreatePerson, yeni anahtar üretir (arayüzdeki "yeni anahtar" ile aynı sınırlar).
func (c *Client) CreatePerson(ctx context.Context, name string) (CreatedPerson, error) {
	var out CreatedPerson
	err := c.Do(ctx, "POST", apiPrefix+"/people", map[string]any{
		"name": name, "kind": "app", "rate_limit_per_min": 60, "max_concurrency": 4}, &out)
	return out, err
}

// SetPersonEnabled, anahtarı duraklatır/sürdürür. Sunucunun uyarısı (varsa) döner.
func (c *Client) SetPersonEnabled(ctx context.Context, id string, enabled bool) (warning string, err error) {
	var out struct {
		Warning string `json:"warning"`
	}
	err = c.Do(ctx, "POST", apiPrefix+"/people/"+url.PathEscape(id)+"/enabled", map[string]any{"enabled": enabled}, &out)
	return out.Warning, err
}

func (c *Client) DeletePerson(ctx context.Context, id string) (warning string, err error) {
	var out struct {
		Warning string `json:"warning"`
	}
	err = c.Do(ctx, "DELETE", apiPrefix+"/people/"+url.PathEscape(id), nil, &out)
	return out.Warning, err
}

// ResetPersonKey, anahtarı yeniler; yeni tam anahtarı verir.
func (c *Client) ResetPersonKey(ctx context.Context, id string) (string, error) {
	var out struct {
		APIKey string `json:"api_key"`
	}
	err := c.Do(ctx, "POST", apiPrefix+"/people/"+url.PathEscape(id)+"/reset-key", map[string]any{}, &out)
	return out.APIKey, err
}

// RevealPersonKey, saklı tam anahtarı verir (saklı değilse *APIError 404).
func (c *Client) RevealPersonKey(ctx context.Context, id string) (string, error) {
	var out struct {
		APIKey string `json:"api_key"`
	}
	err := c.Do(ctx, "POST", apiPrefix+"/people/"+url.PathEscape(id)+"/reveal-key", map[string]any{}, &out)
	return out.APIKey, err
}

// MasterKey, master API anahtarını verir; reset true ise önce yeniler.
func (c *Client) MasterKey(ctx context.Context, reset bool) (key, prefix string, err error) {
	var out struct {
		APIKey    string `json:"api_key"`
		KeyPrefix string `json:"key_prefix"`
	}
	path := apiPrefix + "/master-key"
	if reset {
		path += "/reset"
	}
	err = c.Do(ctx, "POST", path, map[string]any{}, &out)
	return out.APIKey, out.KeyPrefix, err
}

// --- sağlayıcılar -------------------------------------------------------------

func (c *Client) Providers(ctx context.Context) ([]ProviderView, error) {
	var out struct {
		Providers []ProviderView `json:"providers"`
	}
	err := c.Do(ctx, "GET", apiPrefix+"/providers", nil, &out)
	return out.Providers, err
}

// PutProviders, sağlayıcı listesinin TAMAMINI yazar (sunucu API'si böyledir).
func (c *Client) PutProviders(ctx context.Context, providers []map[string]any) error {
	return c.Do(ctx, "PUT", apiPrefix+"/providers", map[string]any{"providers": providers}, nil)
}

// SetProviderEnabled, güncel listeyi çekip yalnız bir sağlayıcının `enabled`
// alanını değiştirir (basic.js toggleProvider ile aynı). Özel sağlayıcıyı açarken
// önce adres sınanır (sunucu adresi bu sınamayla onaylar).
func (c *Client) SetProviderEnabled(ctx context.Context, id string, enabled bool) error {
	views, err := c.Providers(ctx)
	if err != nil {
		return err
	}
	all := make([]map[string]any, 0, len(views))
	var target map[string]any
	for _, v := range views {
		all = append(all, v.Provider)
		if v.ID() == id {
			target = v.Provider
		}
	}
	if target == nil {
		return &APIError{Status: 404, Message: "provider not found"}
	}
	if enabled && Str(target["kind"]) == "custom" {
		res, err := c.TestProvider(ctx, id, Str(target["base_url"]), Bool(target["allow_private"]))
		if err != nil {
			return err
		}
		if !res.OK {
			return &APIError{Status: 502, Message: res.Error}
		}
	}
	target["enabled"] = enabled
	return c.PutProviders(ctx, all)
}

// SetProviderSubscription, sağlayıcının "Ücretli abonelik" bayrağını değiştirir.
// Açıkça seçilmiş ücret türü (billing) bayraktan önce geldiği için onunla çelişmez.
func (c *Client) SetProviderSubscription(ctx context.Context, id string, on bool) error {
	return c.patchProvider(ctx, id, func(p map[string]any) {
		p["subscription"] = on
		switch b := Str(p["billing"]); {
		case on && b != "":
			p["billing"] = "subscription"
		case !on && b == "subscription":
			delete(p, "billing")
		}
	})
}

// SetProviderBilling, ücret türünü yazar ("" = otomatik); eski abonelik bayrağı da uyar.
func (c *Client) SetProviderBilling(ctx context.Context, id, billing string) error {
	return c.patchProvider(ctx, id, func(p map[string]any) {
		p["billing"] = billing
		p["subscription"] = billing == "subscription"
	})
}

// SetProviderAutoAdd, denetimin ve sınamanın yeni model eklemesini açar ya da kapatır.
func (c *Client) SetProviderAutoAdd(ctx context.Context, id string, on bool) error {
	return c.patchProvider(ctx, id, func(p map[string]any) { p["no_auto_add"] = !on })
}

// SetProviderSessionHeader, konuşma kimliği başlığını yazar ("" = yok).
func (c *Client) SetProviderSessionHeader(ctx context.Context, id, header string) error {
	return c.patchProvider(ctx, id, func(p map[string]any) { p["session_header"] = header })
}

// patchProvider, güncel listeyi çekip yalnız bir sağlayıcıyı değiştirir ve listeyi
// yazar; ham haritalar kullanıldığı için diğer alanlar kaybolmaz.
func (c *Client) patchProvider(ctx context.Context, id string, patch func(map[string]any)) error {
	views, err := c.Providers(ctx)
	if err != nil {
		return err
	}
	all := make([]map[string]any, 0, len(views))
	var target map[string]any
	for _, v := range views {
		all = append(all, v.Provider)
		if v.ID() == id {
			target = v.Provider
		}
	}
	if target == nil {
		return &APIError{Status: 404, Message: "provider not found"}
	}
	patch(target)
	return c.PutProviders(ctx, all)
}

// SetProviderKey, sağlayıcı anahtarını kaydeder; anahtar ipucunu (maskeli) verir.
func (c *Client) SetProviderKey(ctx context.Context, id, key string) (hint string, err error) {
	var out struct {
		KeyHint string `json:"key_hint"`
	}
	err = c.Do(ctx, "POST", apiPrefix+"/providers/"+url.PathEscape(id)+"/key", map[string]any{"api_key": key}, &out)
	return out.KeyHint, err
}

func (c *Client) DeleteProviderKey(ctx context.Context, id string) error {
	return c.Do(ctx, "DELETE", apiPrefix+"/providers/"+url.PathEscape(id)+"/key", nil, nil)
}

// TestProvider, bağlantıyı sınar. baseURL/allowPrivate verilirse (özel sağlayıcı)
// arayüzdeki gibi gövdede gönderilir. Sağlayıcı hatası (502, ok=false) Go hatası
// değil, OK=false sonucudur; Error alanı sağlayıcının metnini taşır.
func (c *Client) TestProvider(ctx context.Context, id, baseURL string, allowPrivate bool) (TestResult, error) {
	var body map[string]any
	if baseURL != "" {
		body = map[string]any{"base_url": baseURL, "allow_private": allowPrivate}
	} else {
		body = map[string]any{}
	}
	var out TestResult
	err := c.Do(ctx, "POST", apiPrefix+"/providers/"+url.PathEscape(id)+"/test", body, &out)
	var ae *APIError
	if errors.As(err, &ae) && ae.Data != nil {
		if ok, has := ae.Data["ok"].(bool); has && !ok {
			return TestResult{OK: false, Error: ae.Message, LatencyMS: int64(Num(ae.Data["latency_ms"]))}, nil
		}
	}
	return out, err
}

func (c *Client) DiscoverProvider(ctx context.Context, id string) (DiscoverResult, error) {
	var out DiscoverResult
	err := c.Do(ctx, "POST", apiPrefix+"/providers/"+url.PathEscape(id)+"/discover", map[string]any{}, &out)
	return out, err
}

// --- modeller ------------------------------------------------------------------

func (c *Client) Models(ctx context.Context) ([]Model, error) {
	var out struct {
		Models []Model `json:"models"`
	}
	err := c.Do(ctx, "GET", apiPrefix+"/models", nil, &out)
	return out.Models, err
}

// PutModels, model listesinin TAMAMINI yazar.
func (c *Client) PutModels(ctx context.Context, models []Model) error {
	return c.Do(ctx, "PUT", apiPrefix+"/models", map[string]any{"models": models}, nil)
}

// ErrModelHidden: gizli model doğrudan açılamaz; önce geri getirilmelidir
// (açmak gizliliği sessizce kaldırır ama yönlendirmelere koymazdı).
var ErrModelHidden = errors.New("model is hidden")

// SetModelEnabled, bir modeli açar/kapatır. Elle değişiklik "sistem kapattı"
// işaretini de temizler (elle kapatılan modele model kontrolü dokunmaz).
func (c *Client) SetModelEnabled(ctx context.Context, id string, enabled bool) error {
	models, err := c.Models(ctx)
	if err != nil {
		return err
	}
	found := false
	for _, m := range models {
		if m.ID() == id {
			if enabled && m.Hidden() {
				return ErrModelHidden
			}
			m["enabled"] = enabled
			delete(m, "auto_disabled")
			found = true
		}
		delete(m, "stale") // GET'e özgü hesaplanmış alan
	}
	if !found {
		return &APIError{Status: 404, Message: "model not found"}
	}
	return c.PutModels(ctx, models)
}

// SetModelContext, modelin bağlam penceresini değiştirir (0 = bilinmiyor).
func (c *Client) SetModelContext(ctx context.Context, id string, tokens int64) error {
	models, err := c.Models(ctx)
	if err != nil {
		return err
	}
	found := false
	for _, m := range models {
		if m.ID() == id {
			m["context_window"] = tokens
			found = true
		}
		delete(m, "stale") // GET'e özgü hesaplanmış alan
	}
	if !found {
		return &APIError{Status: 404, Message: "model not found"}
	}
	return c.PutModels(ctx, models)
}

// SetModelFree, modelin "ücretsiz" işaretini koyar ya da kaldırır (web: "$0" düğmesi).
func (c *Client) SetModelFree(ctx context.Context, id string, free bool) error {
	return c.Do(ctx, "POST", apiPrefix+"/models/free", map[string]any{"id": id, "free": free}, nil)
}

// AddModel, sağlayıcının listesinde olmayan bir modeli elle ekler (web: "Elle ekle").
func (c *Client) AddModel(ctx context.Context, providerID, upstreamID, name string) (Model, error) {
	var out struct {
		Model Model `json:"model"`
	}
	body := map[string]any{"upstream_id": upstreamID, "display_name": name}
	err := c.Do(ctx, "POST", apiPrefix+"/providers/"+url.PathEscape(providerID)+"/models", body, &out)
	return out.Model, err
}

// HideModel modeli gizler ve kapatır; model bütün yönlendirmelerden çıkar. Dönen liste,
// modelin çıkarıldığı yönlendirmelerdir.
func (c *Client) HideModel(ctx context.Context, id string) ([]string, error) {
	return c.modelAction(ctx, "hide", id)
}

// UnhideModel gizli modeli açar ve gizlenirken çıkarıldığı yönlendirmelere geri koyar.
func (c *Client) UnhideModel(ctx context.Context, id string) ([]string, error) {
	return c.modelAction(ctx, "unhide", id)
}

// RemoveModel modeli kataloğdan KALICI siler (keşif de geri eklemez; geri getirmek için `models add`).
func (c *Client) RemoveModel(ctx context.Context, id string) ([]string, error) {
	return c.modelAction(ctx, "remove", id)
}

func (c *Client) modelAction(ctx context.Context, action, id string) ([]string, error) {
	var out struct {
		Routes []string `json:"routes"`
	}
	err := c.Do(ctx, "POST", apiPrefix+"/models/"+action, map[string]any{"id": id}, &out)
	return out.Routes, err
}

// --- yönlendirme -----------------------------------------------------------------

func (c *Client) Routing(ctx context.Context) (RoutingInfo, error) {
	var out struct {
		Routing map[string]any `json:"routing"`
	}
	if err := c.Do(ctx, "GET", apiPrefix+"/routing", nil, &out); err != nil {
		return RoutingInfo{}, err
	}
	info := RoutingInfo{Routing: out.Routing, DefaultTier: Str(out.Routing["default_tier"])}
	if arr, ok := out.Routing["routes"].([]any); ok {
		for _, x := range arr {
			m := Map(x)
			info.Routes = append(info.Routes, Route{Name: Str(m["name"]), Models: StrList(m["models"]),
				Mode: Str(m["mode"]), Prompt: Str(m["prompt"]), FreeOnly: Bool(m["free_only"])})
		}
	}
	return info, nil
}

// PutRouting, yönlendirmenin TAMAMINI yazar (kural sürümü de kaydedilir).
func (c *Client) PutRouting(ctx context.Context, routing map[string]any) error {
	return c.Do(ctx, "PUT", apiPrefix+"/routing", routing, nil)
}

func (c *Client) PutDefaultTier(ctx context.Context, tier string) error {
	return c.Do(ctx, "PUT", apiPrefix+"/routing/default-tier", map[string]any{"tier": tier}, nil)
}

// --- sağlık ------------------------------------------------------------------------

// Health, modellerin sağlık kayıtlarını verir.
func (c *Client) Health(ctx context.Context) ([]HealthRow, error) {
	var out struct {
		Health []HealthRow `json:"health"`
	}
	err := c.Do(ctx, "GET", apiPrefix+"/health", nil, &out)
	return out.Health, err
}

// ClearHealth, tek modelin bekletmesini kaldırır. Boş kimlik sunucuda "hepsi"
// demek olduğu için reddedilir.
func (c *Client) ClearHealth(ctx context.Context, model string) error {
	if model == "" {
		return errors.New("model id is empty")
	}
	return c.Do(ctx, "DELETE", apiPrefix+"/health?model="+url.QueryEscape(model), nil, nil)
}

// ClearAllHealth, bütün modellerin bekletmesini kaldırır.
func (c *Client) ClearAllHealth(ctx context.Context) error {
	return c.Do(ctx, "DELETE", apiPrefix+"/health", nil, nil)
}

// --- istekler --------------------------------------------------------------------

func (c *Client) Requests(ctx context.Context, q RequestQuery) ([]RequestRecord, error) {
	v := url.Values{}
	if q.Limit > 0 {
		v.Set("limit", fmt.Sprint(q.Limit))
	}
	if q.Days > 0 {
		v.Set("days", fmt.Sprint(q.Days))
	}
	for k, x := range map[string]string{"person": q.Person, "provider": q.Provider, "model": q.Model, "task": q.Task, "session": q.Session} {
		if x != "" {
			v.Set(k, x)
		}
	}
	var out struct {
		Requests []RequestRecord `json:"requests"`
	}
	err := c.Do(ctx, "GET", apiPrefix+"/requests?"+v.Encode(), nil, &out)
	return out.Requests, err
}

func (c *Client) Request(ctx context.Context, id string) (RequestDetail, error) {
	var out RequestDetail
	err := c.Do(ctx, "GET", apiPrefix+"/requests/"+url.PathEscape(id), nil, &out)
	return out, err
}

// --- ayarlar, paylaşım, parola, yedek ---------------------------------------------------

// PutSettings, ayarları kısmen günceller (örn. {"language":"en"}).
func (c *Client) PutSettings(ctx context.Context, patch map[string]any) error {
	return c.Do(ctx, "PUT", apiPrefix+"/settings", patch, nil)
}

func (c *Client) Sharing(ctx context.Context) (SharingStatus, error) {
	var out struct {
		Sharing struct {
			Mode string `json:"mode"`
		} `json:"sharing"`
		Open         bool `json:"open"`
		ActivePeople int  `json:"active_people"`
	}
	err := c.Do(ctx, "GET", apiPrefix+"/sharing", nil, &out)
	return SharingStatus{Mode: out.Sharing.Mode, Open: out.Open, ActivePeople: out.ActivePeople}, err
}

func (c *Client) SharingOff(ctx context.Context) error {
	return c.Do(ctx, "POST", apiPrefix+"/sharing/off", map[string]any{}, nil)
}

// ChangePassword, yönetim parolasını değiştirir (yanlış mevcut parola → 401).
func (c *Client) ChangePassword(ctx context.Context, current, next string) error {
	return c.Do(ctx, "POST", apiPrefix+"/password", map[string]any{"current": current, "new": next}, nil)
}

// Setup, yönetim parolasını İLK KEZ belirler (parola zaten varsa 409).
// SetupRequired, yönetim parolasının henüz belirlenmediğini söyler. Giriş gerekmez;
// eski sunucuda uç yoktur, o zaman hata döner (çağıran "parola var" sayar).
func (c *Client) SetupRequired(ctx context.Context) (bool, error) {
	var s struct {
		Required bool `json:"required"`
	}
	err := c.Do(ctx, "GET", apiPrefix+"/setup", nil, &s)
	return s.Required, err
}

func (c *Client) Setup(ctx context.Context, password string) error {
	return c.Do(ctx, "POST", apiPrefix+"/setup", map[string]any{"password": password}, nil)
}

// ExportBackup, tam yedeği (sağlayıcı/kişi anahtarları düz metin) ham olarak ve
// sunucunun önerdiği dosya adıyla verir.
func (c *Client) ExportBackup(ctx context.Context) (data []byte, filename string, err error) {
	status, hdr, data, err := c.DoRaw(ctx, "GET", apiPrefix+"/config/export", nil)
	if err != nil {
		return nil, "", err
	}
	if status >= 400 {
		return nil, "", parseAPIError(status, data)
	}
	if _, params, e := mime.ParseMediaType(hdr.Get("Content-Disposition")); e == nil {
		filename = params["filename"]
	}
	return data, filename, nil
}

// ImportResult, yedek içe aktarma yanıtıdır.
type ImportResult struct {
	Providers     int      `json:"providers"` // geri yazılan sağlayıcı anahtarı
	People        int      `json:"people"`
	PeopleSkipped int      `json:"people_skipped"`
	Mode          string   `json:"mode"`
	Warnings      []string `json:"warnings,omitempty"`
}

// BackupPayload, dosyadan okunan yedeği tanır ve UTF-8 BOM'unu atar.
func BackupPayload(data []byte) ([]byte, bool) {
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	var head struct {
		Format string         `json:"format"`
		Config *config.Config `json:"config"`
	}
	ok := json.Unmarshal(data, &head) == nil && head.Format == "tekno-llm-router-backup" && head.Config != nil
	return data, ok
}

// ImportBackup, dışa aktarılmış yedeği yükler; mode "merge" ya da "replace".
func (c *Client) ImportBackup(ctx context.Context, data []byte, mode string) (ImportResult, error) {
	var out ImportResult
	err := c.Do(ctx, "POST", apiPrefix+"/config/import", map[string]any{"mode": mode, "payload": json.RawMessage(data)}, &out)
	return out, err
}

// --- olay akışı (SSE) ----------------------------------------------------------------

// Events, GET /admin/api/events akışını açar. Kanal akış bitince (bağlantı
// koptu, ctx iptal) kapanır; yeniden bağlanmak çağıranın işidir. İlk istek 401
// alırsa bir kez yeniden giriş yapılır.
func (c *Client) Events(ctx context.Context) (<-chan Event, error) {
	// Akış için zaman aşımı yok; ctx iptali bağlantıyı keser.
	resp, err := c.send(ctx, "GET", apiPrefix+"/events", nil)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		return nil, parseAPIError(resp.StatusCode, data)
	}
	ch := make(chan Event, 16)
	go func() {
		defer close(ch)
		defer resp.Body.Close()
		rd := bufio.NewReaderSize(resp.Body, 64<<10)
		var typ string
		var data []string
		flush := func() bool {
			if typ == "" && len(data) == 0 {
				return true
			}
			ev := Event{Type: typ, Data: json.RawMessage(strings.Join(data, "\n"))}
			typ, data = "", nil
			select {
			case ch <- ev:
				return true
			case <-ctx.Done():
				return false
			}
		}
		for {
			line, err := rd.ReadString('\n')
			line = strings.TrimRight(line, "\r\n")
			switch {
			case line == "":
				if !flush() {
					return
				}
			case strings.HasPrefix(line, ":"):
				// yorum / keepalive
			case strings.HasPrefix(line, "event:"):
				typ = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			case strings.HasPrefix(line, "data:"):
				data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
			}
			if err != nil {
				flush()
				return
			}
		}
	}()
	return ch, nil
}
