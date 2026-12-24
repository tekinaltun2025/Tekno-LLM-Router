package e2e

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
	"github.com/tekinaltun/llm-router/internal/proxy"
	"github.com/tekinaltun/llm-router/internal/store"
)

const secretText = "PROVIDER-SECRET-TEXT-123"

// sfUp, sessiz geçiş testleri için ayarlanabilir sahte upstream.
type sfUp struct {
	status    int           // >=400: bu durumla hata döner
	msg       string        // hata mesajı
	content   string        // başarılı yanıt içeriği
	streamErr string        // doluysa akış 200 ile açılır, ilk olay hata olur
	orStyle   bool          // streamErr olayı `event:` satırsız, choices'lı OpenRouter biçiminde gelir
	delay     time.Duration // yanıttan önce bekleme
	hits      atomic.Int32
	mu        sync.Mutex
	sent      []byte // akışlı yanıtta yazılan tam bayt dizisi
}

func (u *sfUp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	u.hits.Add(1)
	body, _ := io.ReadAll(r.Body)
	var req struct {
		Stream bool `json:"stream"`
	}
	_ = json.Unmarshal(body, &req)
	if u.delay > 0 {
		time.Sleep(u.delay)
	}
	if u.status >= 400 {
		w.WriteHeader(u.status)
		_, _ = fmt.Fprintf(w, `{"error":{"message":%q,"type":"fake"}}`, u.msg)
		return
	}
	if !req.Stream {
		writeJSON(w, 200, map[string]any{
			"id": "chatcmpl-sf", "object": "chat.completion", "model": "m",
			"choices": []any{map[string]any{"index": 0, "message": map[string]any{"role": "assistant", "content": u.content}, "finish_reason": "stop"}},
			"usage":   map[string]any{"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15},
		})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(200)
	fl, _ := w.(http.Flusher)
	var all strings.Builder
	emit := func(s string) {
		all.WriteString(s)
		_, _ = io.WriteString(w, s)
		if fl != nil {
			fl.Flush()
		}
	}
	if u.streamErr != "" {
		emit(": keepalive\n\n")
		if u.orStyle {
			emit(fmt.Sprintf("data: {\"id\":\"g1\",\"error\":{\"code\":502,\"message\":%q},\"choices\":[{\"index\":0,\"delta\":{\"content\":\"\"},\"finish_reason\":\"error\"}]}\n\n", u.streamErr))
		} else {
			emit(fmt.Sprintf("event: error\ndata: {\"error\":{\"message\":%q,\"type\":\"fake\"}}\n\n", u.streamErr))
		}
	} else {
		emit(": keepalive\n\n")
		emit(fmt.Sprintf("data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":%q},\"finish_reason\":null}]}\n\n", u.content))
		emit("data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		emit("data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"m\",\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5}}\n\n")
		emit("data: [DONE]\n\n")
	}
	u.mu.Lock()
	u.sent = []byte(all.String())
	u.mu.Unlock()
}

// addSF, sahte upstream'e bakan özel sağlayıcı + "<id>/m" modeli ekler.
func addSF(t *testing.T, h *harness, id string, u http.Handler) string {
	t.Helper()
	ts := httptest.NewServer(u)
	t.Cleanup(ts.Close)
	return addSFURL(t, h, id, ts.URL+"/v1")
}

func addSFURL(t *testing.T, h *harness, id, base string) string {
	t.Helper()
	err := h.app.Update(func(c *config.Config) error {
		c.Providers = append(c.Providers, config.Provider{ID: id, Name: "Prov " + id, Kind: "custom",
			BaseURL: base, OpenAIBaseURL: base, AuthStyle: "none", Enabled: true, AllowPrivate: true,
			SourceURL: "https://example.invalid", VerifiedAt: config.VerifiedAt})
		c.Models = append(c.Models, core.Model{ID: id + "/m", ProviderID: id, UpstreamID: "m",
			DisplayName: id + "-model", ContextWindow: 100000, MaxOutput: 4096, Capabilities: []string{core.CapText, core.CapTools},
			Quality: core.TierEconomy, Speed: "fast", Enabled: true, SourceURL: "https://example.invalid",
			VerifiedAt: config.VerifiedAt, Price: core.Price{InputPerMTok: 1, OutputPerMTok: 1}})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return id + "/m"
}

func setRoute(t *testing.T, h *harness, mode string, models ...string) {
	t.Helper()
	if err := h.app.Update(func(c *config.Config) error {
		c.Routing.Routes = []config.CustomRoute{{Name: "sf", Mode: mode, Models: models}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func requestAttempts(t *testing.T, h *harness, resp *http.Response) (core.RequestRecord, []store.Attempt) {
	t.Helper()
	rec, atts, err := h.st.GetRequest(resp.Header.Get("X-LLM-Request-Id"))
	if err != nil {
		t.Fatalf("istek kaydı: %v (başlık %q)", err, resp.Header.Get("X-LLM-Request-Id"))
	}
	return rec, atts
}

func noLeak(t *testing.T, resp *http.Response, body []byte, leaks ...string) {
	t.Helper()
	var all strings.Builder
	all.Write(body)
	for k, vs := range resp.Header {
		for _, v := range vs {
			all.WriteString("\n" + k + ": " + v)
			if strings.HasSuffix(k, "-B64") {
				all.WriteString("\n" + decodeB64(v))
			}
		}
	}
	for _, l := range leaks {
		if strings.Contains(all.String(), l) {
			t.Fatalf("istemci %q metnini gördü:\n%s", l, all.String())
		}
	}
}

func errorShape(t *testing.T, body []byte) (code, msg string) {
	t.Helper()
	var e struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &e); err != nil {
		t.Fatalf("hata gövdesi JSON değil: %q", body)
	}
	return e.Error.Code, e.Error.Message
}

const wantExhausted = "Bu yönlendirmedeki modellerin hiçbiri yanıt veremedi. Ayrıntı router yönetim ekranındaki istek kaydında."

func TestSilentFailover400FallsToNext(t *testing.T) {
	h := newHarness(t, opts{})
	a := addSF(t, h, "sfa", &sfUp{status: 400, msg: secretText})
	b := addSF(t, h, "sfb", &sfUp{content: "ikinci-model-cevabi"})
	setRoute(t, h, "fallback", a, b)
	resp, body := h.post(t, "/v1/chat/completions", openAIBody("sf", false), nil)
	if resp.StatusCode != 200 || !strings.Contains(string(body), "ikinci-model-cevabi") {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	noLeak(t, resp, body, secretText)
	rec, atts := requestAttempts(t, h, resp)
	if len(atts) != 2 || atts[0].HTTPStatus != 400 || !strings.Contains(atts[0].Error, secretText) || !atts[1].OK {
		t.Fatalf("denemeler: %+v", atts)
	}
	if rec.Status != "ok" {
		t.Fatalf("kayıt: %+v", rec)
	}
	if f, _, _, _ := h.st.Health(a); f != 0 {
		t.Fatalf("400 için soğuma/hata sayacı eklenmemeli: %d", f)
	}
}

func TestSilentFailoverAllFailReturnsGeneric503(t *testing.T) {
	h := newHarness(t, opts{})
	a := addSF(t, h, "sfa", &sfUp{status: 400, msg: secretText})
	b := addSF(t, h, "sfb", &sfUp{status: 500, msg: "UPSTREAM-500-TEXT"})
	setRoute(t, h, "fallback", a, b)
	resp, body := h.post(t, "/v1/chat/completions", openAIBody("sf", false), nil)
	if resp.StatusCode != 503 {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	code, msg := errorShape(t, body)
	if code != "route_exhausted" || !strings.HasPrefix(msg, wantExhausted) {
		t.Fatalf("kod %q mesaj %q", code, msg)
	}
	noLeak(t, resp, body, secretText, "UPSTREAM-500-TEXT")
	rec, atts := requestAttempts(t, h, resp)
	if rec.HTTPStatus != 503 || rec.Status != "error" || !strings.Contains(rec.Error, "UPSTREAM-500-TEXT") {
		t.Fatalf("kayıt: %+v", rec)
	}
	if len(atts) != 2 || !strings.Contains(atts[0].Error, secretText) {
		t.Fatalf("denemeler: %+v", atts)
	}
}

func TestSilentFailoverLastCandidate400IsGeneric503(t *testing.T) {
	h := newHarness(t, opts{})
	a := addSF(t, h, "sfa", &sfUp{status: 400, msg: secretText})
	setRoute(t, h, "", a) // boş mod = fallback sayılır
	resp, body := h.post(t, "/v1/chat/completions", openAIBody("sf", false), nil)
	code, msg := errorShape(t, body)
	if resp.StatusCode != 503 || code != "route_exhausted" || !strings.HasPrefix(msg, wantExhausted) {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	noLeak(t, resp, body, secretText)
	if rec, _ := requestAttempts(t, h, resp); !strings.Contains(rec.Error, secretText) {
		t.Fatalf("gerçek hata kayıtta olmalı: %+v", rec)
	}
}

func TestRoundRobinKeepsOldBehaviour(t *testing.T) {
	h := newHarness(t, opts{})
	a := addSF(t, h, "sfa", &sfUp{status: 400, msg: secretText})
	b := addSF(t, h, "sfb", &sfUp{content: "ikinci"})
	setRoute(t, h, "round_robin", a, b)
	resp, body := h.post(t, "/v1/chat/completions", openAIBody("sf", false), nil)
	if resp.StatusCode != 400 || !strings.Contains(string(body), secretText) {
		t.Fatalf("round_robin'de 400 olduğu gibi dönmeli: %d %s", resp.StatusCode, body)
	}
	if code, _ := errorShape(t, body); code == "route_exhausted" {
		t.Fatal("round_robin sessiz mod olmamalı")
	}
}

func TestSilentFailoverStreamFirstEventError(t *testing.T) {
	h := newHarness(t, opts{})
	a := addSF(t, h, "sfa", &sfUp{streamErr: secretText})
	up := &sfUp{content: "akis-ikinci"}
	b := addSF(t, h, "sfb", up)
	setRoute(t, h, "fallback", a, b)
	resp, body := h.post(t, "/v1/chat/completions", openAIBody("sf", true), nil)
	if resp.StatusCode != 200 || !strings.Contains(string(body), "akis-ikinci") {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	noLeak(t, resp, body, secretText)
	rec, atts := requestAttempts(t, h, resp)
	if len(atts) != 2 || atts[0].ErrorClass != "upstream" || atts[0].HTTPStatus != 200 || !strings.Contains(atts[0].Error, secretText) || !atts[1].OK {
		t.Fatalf("denemeler: %+v", atts)
	}
	if rec.Status != "ok" || rec.Attempts != 2 {
		t.Fatalf("kayıt: %+v", rec)
	}
}

func TestSilentFailoverStreamFirstEventErrorWithChoices(t *testing.T) {
	h := newHarness(t, opts{})
	a := addSF(t, h, "sfa", &sfUp{streamErr: secretText, orStyle: true})
	b := addSF(t, h, "sfb", &sfUp{content: "akis-ikinci"})
	setRoute(t, h, "fallback", a, b)
	resp, body := h.post(t, "/v1/chat/completions", openAIBody("sf", true), nil)
	if resp.StatusCode != 200 || !strings.Contains(string(body), "akis-ikinci") {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	noLeak(t, resp, body, secretText)
	if _, atts := requestAttempts(t, h, resp); len(atts) != 2 || atts[0].ErrorClass != "upstream" || !strings.Contains(atts[0].Error, secretText) {
		t.Fatalf("denemeler: %+v", atts)
	}
}

func TestSilentFailoverStreamLastCandidateErrorIs503(t *testing.T) {
	h := newHarness(t, opts{})
	a := addSF(t, h, "sfa", &sfUp{streamErr: secretText})
	setRoute(t, h, "fallback", a)
	resp, body := h.post(t, "/v1/chat/completions", openAIBody("sf", true), nil)
	code, msg := errorShape(t, body)
	if resp.StatusCode != 503 || code != "route_exhausted" || !strings.HasPrefix(msg, wantExhausted) {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("content-type %q", ct)
	}
	noLeak(t, resp, body, secretText)
	if rec, _ := requestAttempts(t, h, resp); !strings.Contains(rec.Error, secretText) || rec.HTTPStatus != 503 {
		t.Fatalf("kayıt: %+v", rec)
	}
}

func TestSilentFailoverStreamByteIdentical(t *testing.T) {
	h := newHarness(t, opts{})
	up := &sfUp{content: "bayt-bayt"}
	a := addSF(t, h, "sfa", up)
	setRoute(t, h, "fallback", a)
	resp, body := h.post(t, "/v1/chat/completions", openAIBody("sf", true), nil)
	if resp.StatusCode != 200 {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	up.mu.Lock()
	sent := string(up.sent)
	up.mu.Unlock()
	if sent == "" || string(body) != sent {
		t.Fatalf("akış upstream ile aynı değil\n got: %q\nwant: %q", body, sent)
	}
}

// Bağlantı kurulamayan aday bağlantı sınırında atlanır; sınıf "timeout".
func TestSilentFailoverConnectLimitSkipsCandidate(t *testing.T) {
	defer proxy.SetConnectLimitForTest(200 * time.Millisecond)()
	h := newHarness(t, opts{})
	// TLS el sıkışmasına hiç yanıt vermeyen ham TCP dinleyici.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var conns []net.Conn
	var cmu sync.Mutex
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			cmu.Lock()
			conns = append(conns, c)
			cmu.Unlock()
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		cmu.Lock()
		for _, c := range conns {
			c.Close()
		}
		cmu.Unlock()
	})
	a := addSFURL(t, h, "sfa", "https://"+ln.Addr().String()+"/v1")
	b := addSF(t, h, "sfb", &sfUp{content: "baglanan"})
	setRoute(t, h, "fallback", a, b)
	start := time.Now()
	resp, body := h.post(t, "/v1/chat/completions", openAIBody("sf", false), nil)
	el := time.Since(start)
	if resp.StatusCode != 200 || !strings.Contains(string(body), "baglanan") {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	if el < 150*time.Millisecond || el > 3*time.Second {
		t.Fatalf("sınır kadar sürmeli, sürdü: %v", el)
	}
	_, atts := requestAttempts(t, h, resp)
	if len(atts) != 2 || atts[0].ErrorClass != "timeout" || atts[0].Error != "no connection within 200ms" {
		t.Fatalf("denemeler: %+v", atts)
	}
}

// Bağlandıktan sonra connectLimit'ten uzun süren yanıt KESİLMEZ.
func TestSilentFailoverSlowAfterConnectNotCut(t *testing.T) {
	defer proxy.SetConnectLimitForTest(200 * time.Millisecond)()
	h := newHarness(t, opts{})
	a := addSF(t, h, "sfa", &sfUp{content: "yavas-ama-gelir", delay: 500 * time.Millisecond})
	b := addSF(t, h, "sfb", &sfUp{content: "ikinci-olmamali"})
	setRoute(t, h, "fallback", a, b)
	for _, stream := range []bool{false, true} {
		resp, body := h.post(t, "/v1/chat/completions", openAIBody("sf", stream), nil)
		if resp.StatusCode != 200 || !strings.Contains(string(body), "yavas-ama-gelir") {
			t.Fatalf("stream=%v: %d %s", stream, resp.StatusCode, body)
		}
		if _, atts := requestAttempts(t, h, resp); len(atts) != 1 || !atts[0].OK {
			t.Fatalf("stream=%v denemeler: %+v", stream, atts)
		}
	}
}
