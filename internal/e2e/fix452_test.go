package e2e

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
	"github.com/tekinaltun/llm-router/internal/secure"
	"github.com/tekinaltun/llm-router/internal/store"
)

// effortUp, reasoning_effort="medium" reddeden yerel llama.cpp şablonunu taklit eder.
type effortUp struct {
	mu     sync.Mutex
	seen   []string // her istekte gelen reasoning_effort ("" = alan yok)
	always bool     // alan olmasa da aynı 400
}

func (u *effortUp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var req struct {
		Effort string `json:"reasoning_effort"`
	}
	_ = json.Unmarshal(body, &req)
	u.mu.Lock()
	u.seen = append(u.seen, req.Effort)
	u.mu.Unlock()
	if req.Effort == "medium" || u.always {
		writeJSON(w, 400, map[string]any{"error": map[string]any{"message": `reasoning_effort "medium" is not supported by the chat template, supported levels: low, high, xhigh`}})
		return
	}
	writeJSON(w, 200, map[string]any{"id": "c", "object": "chat.completion", "model": "m",
		"choices": []any{map[string]any{"index": 0, "message": map[string]any{"role": "assistant", "content": "tamam-cevap"}, "finish_reason": "stop"}},
		"usage":   map[string]any{"prompt_tokens": 1, "completion_tokens": 1}})
}

func (u *effortUp) got() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]string(nil), u.seen...)
}

func effortBody(effort string) []byte {
	b, _ := json.Marshal(map[string]any{"model": "sf", "reasoning_effort": effort,
		"messages": []any{map[string]any{"role": "user", "content": "hi"}}})
	return b
}

func thinking(t *testing.T, h *harness, ids ...string) {
	t.Helper()
	if err := h.app.Update(func(c *config.Config) error {
		for i := range c.Models {
			for _, id := range ids {
				if c.Models[i].ID == id {
					c.Models[i].Capabilities = append(c.Models[i].Capabilities, core.CapThinking)
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestReasoningEffortRejectedRetriesSameModelWithoutIt(t *testing.T) {
	h := newHarness(t, opts{})
	up := &effortUp{}
	a := addSF(t, h, "sfa", up)
	thinking(t, h, a)
	setRoute(t, h, "fallback", a)
	resp, body := h.post(t, "/v1/chat/completions", effortBody("medium"), nil)
	if resp.StatusCode != 200 || !strings.Contains(string(body), "tamam-cevap") {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	if got := up.got(); len(got) != 2 || got[0] != "medium" || got[1] != "" {
		t.Fatalf("ikinci deneme alansız olmalı: %q", got)
	}
	if f, _, _, _ := h.st.Health(a); f != 0 {
		t.Fatalf("hata sayacı artmamalı: %d", f)
	}
}

func TestReasoningEffortRetryOnceAndKeepsFieldForNextModel(t *testing.T) {
	h := newHarness(t, opts{})
	bad, good := &effortUp{always: true}, &effortUp{}
	a := addSF(t, h, "sfa", bad)
	b := addSF(t, h, "sfb", good)
	thinking(t, h, a, b)
	setRoute(t, h, "fallback", a, b)
	resp, body := h.post(t, "/v1/chat/completions", effortBody("high"), nil)
	if resp.StatusCode != 200 {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	if got := bad.got(); len(got) != 2 {
		t.Fatalf("aynı model en çok bir kez yeniden denenmeli: %q", got)
	}
	if got := good.got(); len(got) != 1 || got[0] != "high" {
		t.Fatalf("sonraki modele özgün değer gitmeli: %q", got)
	}
}

// route_exhausted iletisi kısa nedeni sayılarla söyler; sağlayıcı adı ve metni sızmaz.
func TestExhausted503CarriesShortReason(t *testing.T) {
	h := newHarness(t, opts{})
	a := addSF(t, h, "sfa", &sfUp{status: 500, msg: secretText})
	off := addSF(t, h, "sfoff", &sfUp{content: "x"})
	setRoute(t, h, "fallback", a, off)
	if err := h.app.Update(func(c *config.Config) error {
		for i := range c.Providers {
			if c.Providers[i].ID == "sfoff" {
				c.Providers[i].Enabled = false
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	resp, body := h.post(t, "/v1/chat/completions", openAIBody("sf", false), nil)
	code, msg := errorShape(t, body)
	if resp.StatusCode != 503 || code != "route_exhausted" || !strings.HasPrefix(msg, wantExhausted) {
		t.Fatalf("%d %s %s", resp.StatusCode, code, msg)
	}
	for _, want := range []string{"1 kapalı", "1 sunucu hatası"} {
		if !strings.Contains(msg, want) {
			t.Errorf("iletide %q yok: %s", want, msg)
		}
	}
	noLeak(t, resp, body, secretText)
	if strings.Contains(msg, "sfa") || strings.Contains(msg, "sfoff") {
		t.Errorf("iletide sağlayıcı/model adı olmamalı: %s", msg)
	}
}

// Aday hiç kalmazsa (no_route) istemci uzun model listesi yerine sayıları görür.
func TestNoRoute503IsShort(t *testing.T) {
	h := newHarness(t, opts{})
	a := addSF(t, h, "sfa", &sfUp{content: "x"})
	b := addSF(t, h, "sfb", &sfUp{content: "x"})
	setRoute(t, h, "fallback", a, b)
	if err := h.app.Update(func(c *config.Config) error {
		for i := range c.Models {
			if c.Models[i].ID == a || c.Models[i].ID == b {
				c.Models[i].ContextWindow = 1000
				c.Models[i].MaxOutput = 100
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	long, _ := json.Marshal(map[string]any{"model": "sf", "messages": []any{map[string]any{"role": "user", "content": strings.Repeat("kelime ", 4000)}}})
	resp, body := h.post(t, "/v1/chat/completions", long, nil)
	code, msg := errorShape(t, body)
	if resp.StatusCode != 503 || code != "no_route" {
		t.Fatalf("%d %s %s", resp.StatusCode, code, msg)
	}
	if !strings.Contains(msg, "2 bağlam aşıldı") || strings.Contains(msg, "sfa/m") {
		t.Fatalf("kısa neden bekleniyordu: %s", msg)
	}
	if rec, _ := requestAttempts(t, h, resp); !strings.Contains(rec.Error, "sfa/m") || rec.HTTPStatus != 503 {
		t.Fatalf("tam liste istek kaydında olmalı: %+v", rec)
	}
}

// Kişi anahtarıyla bakılan kullanım kaydı model listesini ya da upstream metnini sızdırmaz.
func TestUsageMeHidesErrorDetails(t *testing.T) {
	h := newHarness(t, opts{})
	a := addSF(t, h, "sfa", &sfUp{status: 500, msg: secretText})
	off := addSF(t, h, "sfoff", &sfUp{content: "x"})
	setRoute(t, h, "fallback", a, off)
	if err := h.app.Update(func(c *config.Config) error {
		for i := range c.Models {
			if c.Models[i].ID == off {
				c.Models[i].Enabled = false
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	key, _, err := secure.APIKey()
	if err != nil {
		t.Fatal(err)
	}
	if err := h.st.CreatePerson(store.Person{ID: "p_u", Name: "U", Kind: "person", KeyPrefix: "x"}, secure.HashToken(key)); err != nil {
		t.Fatal(err)
	}
	auth := map[string]string{"Authorization": "Bearer " + key}
	h.post(t, "/v1/chat/completions", openAIBody("sf", false), auth) // route_exhausted
	if err := h.app.Update(func(c *config.Config) error {
		for i := range c.Models {
			if c.Models[i].ID == a {
				c.Models[i].Enabled = false
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h.post(t, "/v1/chat/completions", openAIBody("sf", false), auth) // no_route
	req, err := http.NewRequest(http.MethodGet, h.ts.URL+"/v1/usage/me", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", auth["Authorization"])
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var out struct {
		Requests []struct{ Status, Error string } `json:"requests"`
	}
	if err := json.Unmarshal(body, &out); err != nil || resp.StatusCode != 200 || len(out.Requests) != 2 {
		t.Fatalf("%d %v %s", resp.StatusCode, err, body)
	}
	for _, r := range out.Requests {
		if r.Error != "" {
			t.Errorf("kişiye hata ayrıntısı dönmemeli: %q", r.Error)
		}
	}
	if strings.Contains(string(body), secretText) || strings.Contains(string(body), off) {
		t.Errorf("sızıntı: %s", body)
	}
}
