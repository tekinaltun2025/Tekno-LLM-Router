package connect

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/tekinaltun/llm-router/internal/devicesig"
)

var allowedPaths = map[string]bool{
	"/v1/chat/completions":      true,
	"/v1/messages":              true,
	"/v1/messages/count_tokens": true,
	"/v1/models":                true,
	"/v1/responses":             true,
	"/v1/usage/me":              true,
	"/healthz":                  true,
}

type Bridge struct {
	State   *State
	Private ed25519.PrivateKey
	Listen  string
	Client  *http.Client
}

// NewBridge loads the paired device and prepares the local loopback bridge.
func NewBridge(listen string) (*Bridge, error) {
	st, err := LoadState()
	if err != nil {
		return nil, err
	}
	privRaw, err := base64.StdEncoding.DecodeString(st.PrivateKey)
	if err != nil || len(privRaw) != ed25519.PrivateKeySize {
		return nil, errors.New("device private key is missing or corrupt")
	}
	if listen == "" {
		listen = "127.0.0.1:8790"
	}
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return nil, err
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return nil, errors.New("the bridge may only listen on loopback")
	}
	client, _ := pinnedStreamClient(st.PinSPKI)
	return &Bridge{State: st, Private: ed25519.PrivateKey(privRaw), Listen: listen, Client: client}, nil
}

func (b *Bridge) Handler() http.Handler {
	allowedHosts := map[string]bool{}
	for _, h := range []string{b.Listen, "127.0.0.1:" + portOf(b.Listen), "localhost:" + portOf(b.Listen),
		"127.0.0.1", "localhost", "[::1]:" + portOf(b.Listen)} {
		allowedHosts[h] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowedHosts[strings.ToLower(r.Host)] {
			http.Error(w, "host not allowed", http.StatusMisdirectedRequest)
			return
		}
		if r.Header.Get("Origin") != "" {
			http.Error(w, "browser-originating requests are not allowed at the bridge", http.StatusForbidden)
			return
		}
		key := localToken(r)
		if key == "" || !secureEqual(key, b.State.LocalToken) {
			http.Error(w, "local token required", http.StatusUnauthorized)
			return
		}
		if !allowedPaths[r.URL.Path] {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/healthz" {
			writeLocalJSON(w, 200, map[string]any{"connected": true, "server": b.State.Server,
				"person_id": b.State.PersonID, "listen": b.Listen, "auto_update": false})
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 32<<20))
		if err != nil {
			http.Error(w, "body too large", 413)
			return
		}
		method := r.Method
		path := r.URL.RequestURI()
		pub, sig, ts, nonce := devicesig.Sign(b.Private, method, path, body)
		upstream := strings.TrimSuffix(b.State.Server, "/") + strings.TrimPrefix(r.URL.Path, "/v1")
		if r.URL.RawQuery != "" {
			upstream += "?" + r.URL.RawQuery
		}
		req, err := http.NewRequestWithContext(r.Context(), method, upstream, bytes.NewReader(body))
		if err != nil {
			http.Error(w, "bad upstream request", 502)
			return
		}
		for _, k := range []string{"Content-Type", "Accept", "Anthropic-Version", "OpenAI-Beta"} {
			if v := r.Header.Get(k); v != "" {
				req.Header.Set(k, v)
			}
		}
		req.Header.Set("Authorization", "Bearer "+b.State.PersonKey)
		req.Header.Set("X-Device-PublicKey", pub)
		req.Header.Set("X-Device-Signature", sig)
		req.Header.Set("X-Device-Timestamp", ts)
		req.Header.Set("X-Device-Nonce", nonce)
		resp, err := b.Client.Do(req)
		if err != nil {
			http.Error(w, "router unreachable: "+err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		for k, vs := range resp.Header {
			switch strings.ToLower(k) {
			case "connection", "keep-alive", "transfer-encoding", "content-length", "set-cookie":
				continue
			}
			for _, v := range vs {
				w.Header().Add(k, v)
			}
		}
		w.Header().Set("X-LLM-Connect", "1")
		w.WriteHeader(resp.StatusCode)
		flusher, _ := w.(http.Flusher)
		buf := make([]byte, 32*1024)
		for {
			n, err := resp.Body.Read(buf)
			if n > 0 {
				if _, werr := w.Write(buf[:n]); werr != nil {
					return
				}
				if flusher != nil {
					flusher.Flush()
				}
			}
			if err != nil {
				return
			}
		}
	})
}

func localToken(r *http.Request) string {
	if a := r.Header.Get("Authorization"); strings.HasPrefix(strings.ToLower(a), "bearer ") {
		return strings.TrimSpace(a[7:])
	}
	return r.Header.Get("x-api-key")
}

func secureEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	var v byte
	for i := 0; i < len(a); i++ {
		v |= a[i] ^ b[i]
	}
	return v == 0
}

func portOf(hostport string) string {
	_, p, err := net.SplitHostPort(hostport)
	if err != nil {
		return "8790"
	}
	return p
}

// Serve runs the bridge until ctx is cancelled. It writes a 0600 pid file so
// `stop` can terminate it cleanly.
func (b *Bridge) Serve(ctx context.Context) error {
	ln, err := net.Listen("tcp", b.Listen)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: b.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 120 * time.Second}
	pidPath := pidFilePath()
	_ = os.WriteFile(pidPath, []byte(strconv.Itoa(os.Getpid())), 0o600)
	defer os.Remove(pidPath)
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	log.Printf("llm-router-connect listening on http://%s/v1 (loopback only)", b.Listen)
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func pidFilePath() string { return homeDir() + "/bridge.pid" }

func StopBridge() error {
	b, err := os.ReadFile(pidFilePath())
	if err != nil {
		return errors.New("bridge is not running")
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		return err
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	if err := p.Signal(os.Interrupt); err != nil {
		return err
	}
	_ = os.Remove(pidFilePath())
	return nil
}

func PrintKey(person bool, jsonOut bool) error {
	st, err := LoadState()
	if err != nil {
		return err
	}
	base := "http://127.0.0.1:8790/v1"
	if jsonOut {
		out := map[string]string{"base_url": base, "local_token": st.LocalToken, "server": st.Server}
		if person {
			out["person_key"] = st.PersonKey
		}
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(b))
		return nil
	}
	fmt.Println("# Use the local bridge (recommended):")
	fmt.Println("base_url=" + base)
	fmt.Println("api_key=" + st.LocalToken)
	if person {
		fmt.Println("# Direct person key (treat as a password; never commit it):")
		fmt.Println("person_key=" + st.PersonKey)
	}
	return nil
}

func Status() error {
	st, err := LoadState()
	if err != nil {
		return err
	}
	privRaw, _ := base64.StdEncoding.DecodeString(st.PrivateKey)
	client, _ := pinnedClient(st.PinSPKI)
	path := "/v1/usage/me"
	pub, sig, ts, nonce := devicesig.Sign(ed25519.PrivateKey(privRaw), http.MethodGet, path, nil)
	req, err := http.NewRequest(http.MethodGet, strings.TrimSuffix(st.Server, "/")+"/usage/me", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+st.PersonKey)
	req.Header.Set("X-Device-PublicKey", pub)
	req.Header.Set("X-Device-Signature", sig)
	req.Header.Set("X-Device-Timestamp", ts)
	req.Header.Set("X-Device-Nonce", nonce)
	resp, err := client.Do(req)
	if err != nil {
		fmt.Println("disconnected:", err)
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != 200 {
		fmt.Printf("disconnected: HTTP %d %s\n", resp.StatusCode, strings.TrimSpace(string(b)))
		return nil
	}
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	fmt.Printf("connected to %s (person %s)\n", st.Server, st.PersonID)
	if v, ok := out["day_usd"]; ok {
		fmt.Printf("spent today: %.6f USD\n", toFloat(v))
	}
	if v, ok := out["remaining_day"]; ok {
		fmt.Printf("remaining today: %.6f USD\n", toFloat(v))
	}
	fmt.Println("updates: manual only; this client never auto-updates")
	return nil
}

func toFloat(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case json.Number:
		f, _ := x.Float64()
		return f
	}
	return 0
}

func writeLocalJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
