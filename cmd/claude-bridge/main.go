// claude-bridge — resmî Claude Code CLI'sini yerel, OpenAI uyumlu bir uca köprüler.
//
// NEDEN: Claude Pro/Team aboneliği API anahtarı vermez. Bu köprü, kullanıcının
// KENDİ makinesindeki resmî `claude` ikilisini (değiştirmeden) `claude -p` ile
// çalıştırır; token/session kopyalamaz, tersine mühendislik yapmaz. Yalnızca
// 127.0.0.1'e bağlanır.
//
// UYARILAR:
//   - Anthropic şartları abonelik kimlik bilgilerinin üçüncü taraf uygulamalara
//     aktarılmasını/başkaları adına yönlendirilmesini yasaklar. Bu köprü yalnız
//     kişisel, tek kullanıcılı, yerel denemeler içindir; paylaşıma açılmamalıdır.
//   - Her istek yeni bir `claude -p` süreci başlatır (~3 sn) ve Claude Code'un
//     sistem bağlamını yükler; abonelik kotasını API'ye göre daha hızlı tüketir.
//   - Araçlar kapatılır (`--tools ""`); model dosya/komut çalıştıramaz.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

const (
	listenDefault = "127.0.0.1:8791"
	requestLimit  = 10 * time.Minute
	maxPromptChar = 200_000 // stdin'den verilir; argüman sınırına takılmaz
	maxSystemChar = 100_000 // argümandır (tek argüman sınırı ~128 KiB)
)

// Bilinen model takma adları ve tam kimlikler (claude --model değerleri).
var modelOrder = []string{"sonnet", "opus", "haiku", "fable",
	"claude-fable-5-2", "claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5"}

// Başka claude-* kimlikleri (yeni sürümler) bu desene uymalı; CLI ayrıca doğrular.
var modelIDPattern = regexp.MustCompile(`^claude-[a-z0-9][a-z0-9.\-]{0,50}(\[[0-9a-z]+\])?$`)

type chatMessage struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

type chatRequest struct {
	Model    string        `json:"model"`
	Messages []chatMessage `json:"messages"`
	Stream   bool          `json:"stream"`
}

type claudeUsage struct {
	InputTokens         int `json:"input_tokens"`
	OutputTokens        int `json:"output_tokens"`
	CacheCreationTokens int `json:"cache_creation_input_tokens"`
	CacheReadTokens     int `json:"cache_read_input_tokens"`
}

type claudeResult struct {
	Type    string      `json:"type"`
	Subtype string      `json:"subtype"`
	Result  string      `json:"result"`
	IsError bool        `json:"is_error"`
	Usage   claudeUsage `json:"usage"`
}

type streamLine struct {
	Type  string `json:"type"`
	Event struct {
		Type  string `json:"type"`
		Delta struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"delta"`
	} `json:"event"`
	Result  string `json:"result"`
	IsError bool   `json:"is_error"`
}

type bridge struct {
	claudeBin string
	workDir   string
	sem       chan struct{}
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	addr := flag.String("addr", listenDefault, "dinlenecek adres (yalnız loopback)")
	claudeFlag := flag.String("claude", "", "claude ikilisinin yolu (varsayılan: PATH)")
	flag.Parse()

	if !strings.HasPrefix(*addr, "127.0.0.1:") && !strings.HasPrefix(*addr, "[::1]:") && !strings.HasPrefix(*addr, "localhost:") {
		return fmt.Errorf("güvenlik: yalnız loopback adresine bağlanılabilir, verilen: %s", *addr)
	}

	bin := *claudeFlag
	if bin == "" {
		bin = os.Getenv("CLAUDE_BIN")
	}
	if bin == "" {
		bin = "claude"
	}
	resolved, err := resolveClaude(bin)
	if err != nil {
		log.Printf("UYARI: claude ikilisi bulunamadı (%v); istekler 502 dönecek", err)
	} else {
		bin = resolved
		log.Printf("claude ikilisi: %s", bin)
	}

	workDir, err := os.MkdirTemp("", "claude-bridge-*")
	if err != nil {
		return fmt.Errorf("geçici çalışma dizini: %w", err)
	}
	defer os.RemoveAll(workDir)

	// SIGINT/SIGTERM: sunucu kapanır, istek bağlamları iptal olur (çocuk
	// süreçler öldürülür) ve defer ile workDir silinir.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	b := &bridge{claudeBin: bin, workDir: workDir, sem: make(chan struct{}, 2)}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", b.handleHealth)
	mux.HandleFunc("GET /v1/models", b.handleModels)
	mux.HandleFunc("POST /v1/chat/completions", b.handleChat)

	srv := &http.Server{
		Addr:              *addr,
		Handler:           localOnly(mux),
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Printf("claude-bridge dinliyor: http://%s/v1", *addr)
	select {
	case err := <-errc:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		log.Printf("kapatılıyor")
		sctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if err := srv.Shutdown(sctx); err != nil {
			_ = srv.Close()
		}
	}
	return nil
}

// localOnly, tarayıcı kaynaklı (DNS rebinding / CSRF) istekleri reddeder:
// Host yalnız loopback adı olabilir, Origin başlığı hiç olmamalıdır.
// /health serbesttir.
func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			next.ServeHTTP(w, r)
			return
		}
		if !loopbackHost(r.Host) {
			writeError(w, http.StatusForbidden, "host izinli değil")
			return
		}
		if r.Header.Get("Origin") != "" {
			writeError(w, http.StatusForbidden, "tarayıcı kaynaklı istekler reddedilir")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func loopbackHost(h string) bool {
	h = strings.ToLower(strings.TrimSpace(h))
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	h = strings.TrimSuffix(strings.TrimPrefix(h, "["), "]")
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

func resolveClaude(bin string) (string, error) {
	if strings.ContainsRune(bin, os.PathSeparator) {
		if st, err := os.Stat(bin); err == nil && !st.IsDir() {
			return bin, nil
		}
		return "", fmt.Errorf("%s bulunamadı", bin)
	}
	if p, err := exec.LookPath(bin); err == nil {
		return p, nil
	}
	home, _ := os.UserHomeDir()
	for _, candidate := range []string{
		filepath.Join(home, ".local", "bin", "claude"),
		filepath.Join(home, ".claude", "local", "claude"),
		"/usr/local/bin/claude",
		"/usr/bin/claude",
	} {
		if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%s PATH'te yok", bin)
}

func (b *bridge) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "claude": b.claudeBin})
}

func (b *bridge) handleModels(w http.ResponseWriter, r *http.Request) {
	data := make([]map[string]any, 0, len(modelOrder))
	for _, id := range modelOrder {
		data = append(data, map[string]any{"id": id, "object": "model", "owned_by": "anthropic"})
	}
	writeJSON(w, http.StatusOK, map[string]any{"object": "list", "data": data})
}

func (b *bridge) handleChat(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "gövde okunamadı")
		return
	}
	var req chatRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "geçersiz JSON")
		return
	}
	model, ok := resolveModel(req.Model)
	if !ok {
		writeError(w, http.StatusBadRequest, "desteklenmeyen model: "+req.Model)
		return
	}
	system, prompt, err := buildPrompt(req.Messages)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(prompt) > maxPromptChar || len(system) > maxSystemChar {
		writeError(w, http.StatusRequestEntityTooLarge, "istem çok uzun")
		return
	}
	if b.claudeBin == "" {
		writeError(w, http.StatusBadGateway, "claude ikilisi yok; Claude Code kurulu ve giriş yapılmış olmalı")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), requestLimit)
	defer cancel()

	select {
	case b.sem <- struct{}{}:
		defer func() { <-b.sem }()
	case <-ctx.Done():
		writeError(w, http.StatusGatewayTimeout, "köprü meşgul")
		return
	}

	args := b.claudeArgs(model, system, req.Stream)
	cmd := exec.CommandContext(ctx, b.claudeBin, args...)
	cmd.Dir = b.workDir
	cmd.Env = claudeEnv()
	cmd.Stdin = strings.NewReader(prompt) // argüman boyut sınırına takılmamak için
	setupProcessGroup(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if req.Stream {
		b.streamChat(w, r, cmd, model, &stderr)
		return
	}

	start := time.Now()
	out, err := cmd.Output()
	if err != nil {
		log.Printf("claude hatası: %v · stderr: %s", err, truncate(stderr.String(), 600))
		writeError(w, http.StatusBadGateway, "claude çalıştırılamadı: "+truncate(stderr.String(), 300))
		return
	}
	var res claudeResult
	if err := json.Unmarshal(out, &res); err != nil {
		writeError(w, http.StatusBadGateway, "claude çıktısı çözümlenemedi")
		return
	}
	if res.IsError || res.Subtype == "error" {
		writeError(w, http.StatusBadGateway, "claude hata döndürdü: "+truncate(res.Result, 300))
		return
	}
	usage := openAIUsage(res.Usage)
	writeJSON(w, http.StatusOK, map[string]any{
		"id":      responseID(),
		"object":  "chat.completion",
		"created": start.Unix(),
		"model":   model,
		"choices": []any{map[string]any{
			"index": 0, "finish_reason": "stop",
			"message": map[string]any{"role": "assistant", "content": res.Result},
		}},
		"usage": usage,
	})
}

func (b *bridge) streamChat(w http.ResponseWriter, r *http.Request, cmd *exec.Cmd, model string, stderr *bytes.Buffer) {
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "stdout açılamadı")
		return
	}
	if err := cmd.Start(); err != nil {
		log.Printf("claude başlatılamadı: %v · stderr: %s", err, truncate(stderr.String(), 300))
		writeError(w, http.StatusBadGateway, "claude başlatılamadı")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	fl, _ := w.(http.Flusher)
	if fl != nil {
		fl.Flush()
	}

	id := responseID()
	created := time.Now().Unix()
	sentText := false
	resultErr := ""
	reader := bufio.NewReaderSize(stdout, 1<<20)
	for {
		line, readErr := reader.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			var ev streamLine
			if json.Unmarshal(line, &ev) == nil {
				if ev.Type == "stream_event" && ev.Event.Type == "content_block_delta" &&
					ev.Event.Delta.Type == "text_delta" && ev.Event.Delta.Text != "" {
					writeSSEChunk(w, fl, id, created, model, ev.Event.Delta.Text, false, false)
					sentText = true
				}
				if ev.Type == "result" && ev.IsError {
					resultErr = ev.Result
					if resultErr == "" {
						resultErr = "claude hata döndürdü"
					}
				} else if ev.Type == "result" && !sentText && ev.Result != "" {
					writeSSEChunk(w, fl, id, created, model, ev.Result, false, false)
					sentText = true
				}
			}
		}
		if readErr != nil {
			break
		}
	}

	waitErr := cmd.Wait()
	if resultErr != "" {
		log.Printf("claude akış sonucu hata: %s", truncate(resultErr, 300))
		writeSSEError(w, fl, "claude hata döndürdü: "+truncate(resultErr, 300))
		return
	}
	if waitErr != nil {
		// Kesik yanıt "stop" gibi gösterilmez.
		log.Printf("claude akış hatası: %v · stderr: %s", waitErr, truncate(stderr.String(), 600))
		writeSSEError(w, fl, "claude çalıştırılamadı: "+truncate(stderr.String(), 300))
		return
	}
	writeSSEChunk(w, fl, id, created, model, "", true, false)
	if fl != nil {
		fl.Flush()
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
	if fl != nil {
		fl.Flush()
	}
}

// claudeArgs, istemi içermez; istem stdin'den verilir.
func (b *bridge) claudeArgs(model, system string, stream bool) []string {
	args := []string{
		"-p",
		"--model", model,
		"--tools", "",
		"--strict-mcp-config",
		"--disable-slash-commands",
		"--no-session-persistence",
		"--system-prompt", system,
	}
	if stream {
		args = append(args, "--output-format", "stream-json", "--verbose", "--include-partial-messages")
	} else {
		args = append(args, "--output-format", "json")
	}
	return args
}

// claudeEnv, abonelik yerine API faturasına düşmemek için API anahtarı
// değişkenlerini alt süreçten çıkarır; depolanmış Claude girişi kullanılır.
func claudeEnv() []string {
	env := make([]string, 0, len(os.Environ()))
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, "ANTHROPIC_API_KEY=") || strings.HasPrefix(e, "ANTHROPIC_AUTH_TOKEN=") {
			continue
		}
		env = append(env, e)
	}
	return env
}

func resolveModel(id string) (string, bool) {
	id = strings.ToLower(strings.TrimSpace(id))
	if i := strings.LastIndex(id, "/"); i >= 0 {
		id = id[i+1:]
	}
	for _, known := range modelOrder {
		if id == known {
			return known, true
		}
	}
	// Başka bir claude-* kimliği (örn. yeni sürüm): claude CLI kendisi de doğrular.
	if modelIDPattern.MatchString(id) {
		return id, true
	}
	return "", false
}

func buildPrompt(messages []chatMessage) (system, prompt string, err error) {
	var sysParts []string
	var turns []string
	for _, m := range messages {
		text := strings.TrimSpace(contentText(m.Content))
		if text == "" {
			continue
		}
		switch strings.ToLower(m.Role) {
		case "system", "developer":
			sysParts = append(sysParts, text)
		case "user":
			turns = append(turns, "User: "+text)
		case "assistant":
			turns = append(turns, "Assistant: "+text)
		}
	}
	if len(turns) == 0 {
		return "", "", errors.New("en az bir kullanıcı mesajı gerekli")
	}
	if len(sysParts) == 0 {
		sysParts = append(sysParts, "Sen yardımcı bir asistansın. Yalnızca metinle yanıt ver; araç, dosya veya komut kullanma.")
	}
	return strings.Join(sysParts, "\n\n"), strings.Join(turns, "\n\n"), nil
}

func contentText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		var b strings.Builder
		for _, p := range parts {
			if p.Type == "text" {
				b.WriteString(p.Text)
			}
		}
		return b.String()
	}
	return ""
}

func openAIUsage(u claudeUsage) map[string]any {
	prompt := u.InputTokens + u.CacheCreationTokens + u.CacheReadTokens
	return map[string]any{
		"prompt_tokens":     prompt,
		"completion_tokens": u.OutputTokens,
		"total_tokens":      prompt + u.OutputTokens,
	}
}

func writeSSEChunk(w http.ResponseWriter, fl http.Flusher, id string, created int64, model, text string, finish, first bool) {
	delta := map[string]any{}
	if text != "" {
		delta["content"] = text
	}
	var finishReason any
	if finish {
		finishReason = "stop"
	}
	payload := map[string]any{
		"id": id, "object": "chat.completion.chunk", "created": created, "model": model,
		"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finishReason}},
	}
	b, _ := json.Marshal(payload)
	fmt.Fprintf(w, "data: %s\n\n", b)
	if fl != nil {
		fl.Flush()
	}
}

func writeSSEError(w http.ResponseWriter, fl http.Flusher, msg string) {
	b, _ := json.Marshal(map[string]any{"error": map[string]any{"message": msg, "type": "bridge_error"}})
	fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", b)
	if fl != nil {
		fl.Flush()
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{"error": map[string]any{"message": msg, "type": "bridge_error"}})
}

func responseID() string {
	return fmt.Sprintf("chatcmpl-%d", time.Now().UnixNano())
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
