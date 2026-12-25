package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/tekinaltun/llm-router/internal/guard"
	"github.com/tekinaltun/llm-router/internal/quota"
)

// extField, dış kaynaktan gelen yanıtın düzleştirilmiş bir satırıdır.
type extField struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

var secretKeyRe = regexp.MustCompile(`(?i)(access_?token|refresh_?token|api_?key|secret|password|authorization|credential)`)

// flatten, JSON'u "a.b.c" yollu satırlara indirger (en çok 3 derinlik, 60 satır).
// Parola/anahtar benzeri alanlar atlanır; şema belgesiz olduğundan yanıt olduğu gibi gösterilir.
func flatten(prefix string, v any, depth int, out *[]extField) {
	if len(*out) >= 60 {
		return
	}
	switch x := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			if !secretKeyRe.MatchString(k) {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			p := k
			if prefix != "" {
				p = prefix + "." + k
			}
			if depth >= 3 {
				continue
			}
			flatten(p, x[k], depth+1, out)
		}
	case []any:
		for i, e := range x {
			if i >= 10 {
				break
			}
			flatten(fmt.Sprintf("%s[%d]", prefix, i), e, depth+1, out)
		}
	case nil:
	case float64:
		*out = append(*out, extField{prefix, strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.4f", x), "0"), ".")})
	default:
		*out = append(*out, extField{prefix, fmt.Sprint(x)})
	}
}

type extQuota struct {
	OK        bool       `json:"ok"`
	State     string     `json:"state,omitempty"` // missing | login | error | ok
	Error     string     `json:"error,omitempty"`
	Hint      string     `json:"hint,omitempty"`
	Provider  string     `json:"provider,omitempty"`
	Fields    []extField `json:"fields,omitempty"`
	FetchedAt string     `json:"fetched_at,omitempty"`
	// TokenPlan: yuvarlanmamış ham yanıttan okunan pencereler (yalnız kota yöneticisi için).
	TokenPlan []quota.Window `json:"-"`
}

var (
	ccMu, bailMu sync.Mutex
	ccCache      extQuota
	ccAt         time.Time
	bailCache    extQuota
	bailAt       time.Time
)

// fetchCommandCodeQuota: Command Code sağlayıcısının kayıtlı anahtarıyla
// resmî olmayan /alpha/billing/credits ucundan kalan kredi ve pencere bilgisini alır.
func (s *Server) fetchCommandCodeQuota(force bool) extQuota {
	ccMu.Lock()
	defer ccMu.Unlock()
	if cacheServes(force, ccAt, ccCache.FetchedAt != "", ccCache.OK, 60*time.Second) {
		return ccCache
	}
	q := extQuota{FetchedAt: time.Now().UTC().Format(time.RFC3339)}
	done := func() extQuota { ccCache, ccAt = q, time.Now(); return q }
	cfg := s.App.Config()
	var pid string
	for _, p := range cfg.Providers {
		if u, err := url.Parse(p.BaseURL); err == nil && u.Hostname() == "api.commandcode.ai" && p.Enabled {
			pid = p.ID
			break
		}
	}
	if pid == "" {
		q.State = "missing"
		q.Error = "Command Code sağlayıcısı eklenmemiş"
		return done()
	}
	p, _ := cfg.Provider(pid)
	q.Provider = p.Name
	key, _, err := s.App.Registry.Secret(p)
	if err != nil || key == "" {
		q.State = "login"
		q.Error = "Command Code sağlayıcısının API anahtarı yok"
		return done()
	}
	req, _ := http.NewRequest(http.MethodGet, "https://api.commandcode.ai/alpha/billing/credits", nil)
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	resp, err := guard.SafeClient(false, 10*time.Second).Do(req)
	if err != nil {
		q.State, q.Error = "error", "Kota sorgulanamadı: "+err.Error()
		return done()
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != 200 {
		q.State = "error"
		q.Error = fmt.Sprintf("Kota ucu HTTP %d döndü (resmî olmayan uç değişmiş olabilir)", resp.StatusCode)
		return done()
	}
	var raw any
	if json.Unmarshal(body, &raw) != nil {
		q.State, q.Error = "error", "Kota yanıtı okunamadı"
		return done()
	}
	flatten("", raw, 0, &q.Fields)
	if len(q.Fields) == 0 {
		q.State, q.Error = "error", "Kota yanıtı boş"
		return done()
	}
	q.OK, q.State = true, "ok"
	return done()
}

func findBL() string {
	if p, err := exec.LookPath("bl"); err == nil {
		return p
	}
	if home, err := os.UserHomeDir(); err == nil {
		c := filepath.Join(home, ".local", "bin", "bl")
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

// fetchBailianQuota: kurulu Bailian CLI (bl) varsa Token Plan kotasını ve
// ücretsiz kota özetini okur. CLI yoksa veya giriş yapılmamışsa durum bunu söyler.
func fetchBailianQuota(force bool) extQuota {
	bailMu.Lock()
	defer bailMu.Unlock()
	if cacheServes(force, bailAt, bailCache.FetchedAt != "", bailCache.OK, 120*time.Second) {
		return bailCache
	}
	q := extQuota{FetchedAt: time.Now().UTC().Format(time.RFC3339)}
	done := func() extQuota { bailCache, bailAt = q, time.Now(); return q }
	bl := findBL()
	if bl == "" {
		q.State = "missing"
		q.Error = "Bailian CLI (bl) bu makinede kurulu değil"
		return done()
	}
	lastRunErr := ""
	for _, sub := range [][]string{{"usage", "token-plan"}, {"usage", "summary"}} {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		args := append(append([]string{}, sub...), "--output", "json")
		cmd := exec.CommandContext(ctx, bl, args...)
		var so, se bytes.Buffer
		cmd.Stdout, cmd.Stderr = &so, &se
		runErr := cmd.Run()
		cancel()
		// CLI hata JSON'unu stdout'a ya da stderr'e yazabilir; önce başarılı çıktıya bak.
		var raw map[string]any
		if json.Unmarshal(so.Bytes(), &raw) != nil && json.Unmarshal(se.Bytes(), &raw) != nil {
			if runErr != nil {
				lastRunErr = fmt.Sprintf("bl %s: %v", strings.Join(sub, " "), runErr)
			}
			continue
		}
		// Süresi dolmuş oturum, errorCode içinde "NotLogined" döner.
		expired := bytes.Contains(so.Bytes(), []byte("NotLogined")) || bytes.Contains(se.Bytes(), []byte("NotLogined"))
		e, failed := raw["error"].(map[string]any)
		msg, _ := e["message"].(string)
		if expired || strings.Contains(strings.ToLower(msg), "console access token") {
			q.State, q.Error = "login", "Bailian CLI'de konsol girişi yapılmamış"
			q.Hint = tokenPlanLogin
			return done()
		}
		if failed {
			continue
		}
		if sub[1] == "token-plan" {
			q.TokenPlan = tokenPlanWindows(raw)
		}
		var rows []extField
		flatten("", raw, 0, &rows)
		for _, r := range rows {
			q.Fields = append(q.Fields, extField{sub[1] + "." + r.Key, r.Value})
		}
	}
	if len(q.Fields) == 0 {
		q.State, q.Error = "error", "Bailian CLI kota verisi döndürmedi"
		if lastRunErr != "" {
			q.Error += " (" + lastRunErr + ")"
		}
		return done()
	}
	q.OK, q.State = true, "ok"
	return done()
}
