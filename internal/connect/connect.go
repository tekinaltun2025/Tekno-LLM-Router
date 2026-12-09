package connect

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/tekinaltun/llm-router/internal/devicesig"
)

type State struct {
	Server     string `json:"server"`
	PersonID   string `json:"person_id,omitempty"`
	DeviceName string `json:"device_name,omitempty"`
	PublicKey  string `json:"public_key,omitempty"`
	PinSPKI    string `json:"pin_spki_sha256,omitempty"`
	Keyring    bool   `json:"keyring,omitempty"`
	PersonKey  string `json:"person_key,omitempty"`
	LocalToken string `json:"local_token,omitempty"`
	PrivateKey string `json:"private_key,omitempty"`
}

func homeDir() string {
	if x := os.Getenv("LLM_ROUTER_CONNECT_HOME"); x != "" {
		return x
	}
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "llm-router-connect")
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".config", "llm-router-connect")
}

func statePath() string { return filepath.Join(homeDir(), "state.json") }

// SaveState stores secrets in the OS keyring when possible. The plain file is
// always 0600 and, when a keyring is used, contains only metadata.
func SaveState(s *State) error {
	if err := os.MkdirAll(homeDir(), 0o700); err != nil {
		return err
	}
	secrets := map[string]string{"person_key": s.PersonKey, "local_token": s.LocalToken, "private_key": s.PrivateKey}
	secretJSON, _ := json.Marshal(secrets)
	stored := false
	if !testing() {
		if ok := keyringPut(string(secretJSON)); ok {
			stored = true
		}
	}
	meta := *s
	if stored {
		meta.Keyring = true
		meta.PersonKey = ""
		meta.LocalToken = ""
		meta.PrivateKey = ""
	} else {
		meta.Keyring = false
	}
	b, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	tmp := statePath() + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil && !errors.Is(err, os.ErrPermission) {
		// best effort on non-posix
	}
	return os.Rename(tmp, statePath())
}

func LoadState() (*State, error) {
	b, err := os.ReadFile(statePath())
	if err != nil {
		return nil, fmt.Errorf("no pairing found (%s): %w", statePath(), err)
	}
	var s State
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	if s.Keyring {
		raw, ok := keyringGet()
		if !ok {
			return nil, errors.New("secrets are in the keyring but could not be read")
		}
		var secrets map[string]string
		if err := json.Unmarshal([]byte(raw), &secrets); err != nil {
			return nil, err
		}
		s.PersonKey = secrets["person_key"]
		s.LocalToken = secrets["local_token"]
		s.PrivateKey = secrets["private_key"]
	}
	if s.Server == "" || s.PersonKey == "" || s.PrivateKey == "" {
		return nil, errors.New("pairing state is incomplete")
	}
	return &s, nil
}

func DeleteState() {
	_ = os.Remove(statePath())
	keyringDelete()
}

func NewDevice() (priv ed25519.PrivateKey, pubB64 string, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, "", err
	}
	return priv, base64.StdEncoding.EncodeToString(pub), nil
}

func NormalizeServer(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", errors.New("server must be an http(s) URL")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return "", errors.New("server must be http or https")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	if !strings.HasSuffix(u.Path, "/v1") {
		u.Path += "/v1"
	}
	u.RawQuery, u.Fragment = "", ""
	return u.String(), nil
}

type PairResponse struct {
	PairingID string `json:"pairing_id"`
	Secret    string `json:"secret"`
	Status    string `json:"status"`
}

type PairOptions struct {
	Server     string
	Invite     string
	DeviceName string
	PinSPKI    string
	Timeout    time.Duration
	OnStatus   func(string)
}

// Pair redeems an invite, waits for owner approval and stores the resulting
// device credentials. The person key is never written to a client config file.
func Pair(opts PairOptions) (*State, error) {
	server, err := NormalizeServer(opts.Server)
	if err != nil {
		return nil, err
	}
	priv, pub, err := NewDevice()
	if err != nil {
		return nil, err
	}
	client, observed := pinnedClient(opts.PinSPKI)
	body, _ := json.Marshal(map[string]string{"invite": opts.Invite, "device_name": opts.DeviceName,
		"public_key": pub})
	req, err := http.NewRequest(http.MethodPost, server+"/pair", strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	rb, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
	if resp.StatusCode != 202 && resp.StatusCode != 200 {
		return nil, fmt.Errorf("pairing rejected: HTTP %d: %s", resp.StatusCode, trim(rb))
	}
	var pr PairResponse
	if err := json.Unmarshal(rb, &pr); err != nil || pr.PairingID == "" {
		return nil, errors.New("unexpected pairing response")
	}
	deadline := time.Now().Add(opts.Timeout)
	if opts.Timeout <= 0 {
		deadline = time.Now().Add(15 * time.Minute)
	}
	for time.Now().Before(deadline) {
		time.Sleep(2 * time.Second)
		if opts.OnStatus != nil {
			opts.OnStatus("waiting for owner approval")
		}
		u := server + "/pair/" + url.PathEscape(pr.PairingID) + "?secret=" + url.QueryEscape(pr.Secret)
		resp, err := client.Get(u)
		if err != nil {
			continue
		}
		pb, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		var status struct {
			Status   string `json:"status"`
			APIKey   string `json:"api_key"`
			PersonID string `json:"person_id"`
		}
		_ = json.Unmarshal(pb, &status)
		switch status.Status {
		case "pending":
			continue
		case "denied":
			return nil, errors.New("owner denied the pairing request")
		case "approved":
			if status.APIKey == "" {
				return nil, errors.New("approval did not include a key")
			}
			local, err := randomToken(24)
			if err != nil {
				return nil, err
			}
			st := &State{Server: server, PersonID: status.PersonID, DeviceName: opts.DeviceName,
				PublicKey: pub, PersonKey: status.APIKey, LocalToken: local,
				PrivateKey: base64.StdEncoding.EncodeToString(priv), PinSPKI: first(opts.PinSPKI, observed())}
			if err := SaveState(st); err != nil {
				return nil, err
			}
			return st, nil
		}
	}
	return nil, errors.New("pairing timed out")
}

func first(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

func trim(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 300 {
		return s[:300] + "…"
	}
	return s
}

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// pinnedClient pins the server's SPKI hash. Pin boşsa normal (CA) sertifika
// doğrulaması yapılır; ilk görülen sertifika geri çağrıyla bildirilir.
// Kısa (30 sn) toplam zaman aşımı vardır: eşleştirme/durum gibi kısa çağrılar için.
func pinnedClient(pin string) (*http.Client, func() string) {
	return newPinnedClient(pin, false)
}

// pinnedStreamClient, köprü akışları içindir: toplam Client.Timeout yoktur
// (uzun SSE akışları kesilmesin), yalnız yanıt başlığı beklenir.
func pinnedStreamClient(pin string) (*http.Client, func() string) {
	return newPinnedClient(pin, true)
}

func newPinnedClient(pin string, stream bool) (*http.Client, func() string) {
	var mu sync.Mutex
	var observed string
	tr := &http.Transport{
		Proxy:               nil,
		TLSHandshakeTimeout: 15 * time.Second,
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			// Yalnız pin varsa CA doğrulaması SPKI sabitlemesiyle değiştirilir.
			InsecureSkipVerify: pin != "",
			VerifyConnection: func(cs tls.ConnectionState) error {
				if len(cs.PeerCertificates) == 0 {
					return errors.New("no server certificate")
				}
				h, err := devicesig.SPKIHash(cs.PeerCertificates[0].Raw)
				if err != nil {
					return err
				}
				mu.Lock()
				if observed == "" {
					observed = h
				}
				mu.Unlock()
				if pin != "" && h != pin {
					return errors.New("server certificate pin mismatch")
				}
				return nil
			},
		},
	}
	c := &http.Client{Transport: tr, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		return errors.New("redirects are not followed")
	}}
	if stream {
		tr.ResponseHeaderTimeout = 60 * time.Second
	} else {
		c.Timeout = 30 * time.Second
	}
	return c, func() string { mu.Lock(); defer mu.Unlock(); return observed }
}

func testing() bool { return os.Getenv("LLM_ROUTER_CONNECT_FILE_ONLY") == "1" }

// --- keyring -------------------------------------------------------------

func keyringPut(data string) bool {
	if p, err := exec.LookPath("secret-tool"); err == nil {
		cmd := exec.Command(p, "store", "--label=llm-router-connect", "service", "llm-router-connect", "account", "device")
		cmd.Stdin = strings.NewReader(data)
		return cmd.Run() == nil
	}
	if p, err := exec.LookPath("security"); err == nil { // macOS
		cmd := exec.Command(p, "add-generic-password", "-U", "-a", "llm-router-connect", "-s", "llm-router-connect", "-w", data)
		return cmd.Run() == nil
	}
	return false
}

func keyringGet() (string, bool) {
	if p, err := exec.LookPath("secret-tool"); err == nil {
		out, err := exec.Command(p, "lookup", "service", "llm-router-connect", "account", "device").Output()
		return string(out), err == nil && len(out) > 0
	}
	if p, err := exec.LookPath("security"); err == nil {
		out, err := exec.Command(p, "find-generic-password", "-a", "llm-router-connect", "-s", "llm-router-connect", "-w").Output()
		return strings.TrimSpace(string(out)), err == nil && len(out) > 0
	}
	return "", false
}

func keyringDelete() {
	if p, err := exec.LookPath("secret-tool"); err == nil {
		_ = exec.Command(p, "clear", "service", "llm-router-connect", "account", "device").Run()
	}
	if p, err := exec.LookPath("security"); err == nil {
		_ = exec.Command(p, "delete-generic-password", "-a", "llm-router-connect", "-s", "llm-router-connect").Run()
	}
}

func HashPin(certDER []byte) string {
	h, _ := devicesig.SPKIHash(certDER)
	return h
}
