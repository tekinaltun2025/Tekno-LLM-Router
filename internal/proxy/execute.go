package proxy

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/tekinaltun/llm-router/internal/codec"
	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
	"github.com/tekinaltun/llm-router/internal/provider"
	"github.com/tekinaltun/llm-router/internal/router"
	"github.com/tekinaltun/llm-router/internal/store"
)

type execResult struct {
	status      string
	httpStatus  int
	usage       core.Usage
	cost        core.Cost
	errMsg      string
	attempts    int
	estimated   bool
	respText    string
	headersSent bool
	server      string
	// clientMsg/clientCode doluysa istemciye errMsg yerine bunlar yazılır (errMsg
	// gerçek hata olarak istek kaydında kalır).
	clientMsg  string
	clientCode string
}

// routeExhaustedMsg, sessiz geçiş modunda tüm adaylar tükenince istemciye dönen mesajdır;
// sonuna yalnız sayılardan oluşan kısa neden (exhaustedReason) eklenir.
const routeExhaustedMsg = "Bu yönlendirmedeki modellerin hiçbiri yanıt veremedi. Ayrıntı router yönetim ekranındaki istek kaydında."

// silentExhausted, sonucu istemciye genel 503 route_exhausted döndürecek şekilde işaretler;
// gerçek hata (redactSecrets'ten geçmiş) errMsg'de, yani istek kaydında kalır.
func (res *execResult) silentExhausted(errMsg string) {
	res.status = "error"
	res.httpStatus = http.StatusServiceUnavailable
	res.errMsg = errMsg
	res.clientMsg = routeExhaustedMsg
	res.clientCode = "route_exhausted"
}

func (p *Proxy) execute(w http.ResponseWriter, r *http.Request, parsed *core.ChatRequest,
	pr *Principal, d *core.Decision, model core.Model, reqID string, started time.Time, source string) {
	cfg := p.App.Config()
	// Her aday kendi sağlayıcısının AllowPrivate değerine uygun (Registry'de
	// önbelleklenmiş, paylaşımlı) istemciyle denenir.
	clientFor := p.App.Registry.Client
	// Eşzamanlılık yuvası: her turun başında ve çıkışta (defer) bırakılır; sızıntı olmaz.
	var releaseProv func()
	defer func() {
		if releaseProv != nil {
			releaseProv()
		}
	}()
	var attempts []store.Attempt
	var lastStatus int
	var lastBody []byte
	var lastErr error
	var lastModel core.Model
	var lastTarget provider.Target
	result := execResult{httpStatus: 502, status: "error"}

	silent := d.SilentFailover
	reasoningTried := map[string]bool{}
	dropEffort := map[string]bool{} // yalnız bu istek: reasoning_effort'u reddeden model
	for i := 0; i < len(d.Candidates); i++ {
		cand := d.Candidates[i]
		lastBody = nil // önceki adayın gövdesi bu denemeye karışmasın
		if releaseProv != nil {
			releaseProv()
			releaseProv = nil
		}
		m, ok := cfg.Model(cand.ModelID)
		if !ok {
			continue
		}
		if i > 0 && !p.App.Engine.HealthOK(m.ID, time.Now()) {
			// Bu istek sırasında (ya da karardan sonra) bekletilmiş: sağlayıcıya hiç gitme.
			attempts = append(attempts, store.Attempt{RequestID: reqID, TS: time.Now().UTC(),
				Provider: m.ProviderID, Model: m.ID, OK: false, ErrorClass: "parked", Error: "model is parked after an earlier failure"})
			continue
		}
		allowPrivate := false
		if prov, ok := cfg.Provider(m.ProviderID); ok {
			allowPrivate = prov.AllowPrivate
		}
		if prov, ok := cfg.Provider(m.ProviderID); ok && prov.FreeTier {
			now := time.Now().UTC()
			dayBucket := now.Format("2006-01-02")
			minBucket := now.Format("200601021504")
			if prov.FreeRPD > 0 {
				n, _ := p.App.Store.IncrQuota(prov.ID, "day", dayBucket)
				if n > int64(prov.FreeRPD) {
					d.Warnings = append(d.Warnings, fmt.Sprintf("%s günlük ücretsiz kotası doldu; yedek hedefe geçildi", prov.Name))
					attempts = append(attempts, store.Attempt{RequestID: reqID, TS: time.Now().UTC(), Provider: m.ProviderID, Model: m.ID, OK: false, ErrorClass: "quota", Error: "daily free quota exhausted"})
					continue
				}
			}
			if prov.FreeRPM > 0 {
				n, _ := p.App.Store.IncrQuota(prov.ID, "minute", minBucket)
				if n > int64(prov.FreeRPM) {
					d.Warnings = append(d.Warnings, fmt.Sprintf("%s dakikalık ücretsiz kotası doldu; yedek hedefe geçildi", prov.Name))
					attempts = append(attempts, store.Attempt{RequestID: reqID, TS: time.Now().UTC(), Provider: m.ProviderID, Model: m.ID, OK: false, ErrorClass: "quota", Error: "minute free quota exhausted"})
					continue
				}
			}
		}
		target, err := p.App.Registry.Resolve(m, parsed.Format)
		if err != nil {
			lastErr = err
			attempts = append(attempts, store.Attempt{RequestID: reqID, TS: time.Now().UTC(),
				Provider: m.ProviderID, Model: m.ID, OK: false, ErrorClass: "config", Error: err.Error()})
			continue
		}
		limitEstimate := parsed.EstTokens + limitOutputEstimate(parsed, cfg.Routing.OutputReserveTokens)
		if err := p.App.Limits.CheckProvider(target.Provider, limitEstimate); err != nil {
			lastErr = err
			d.Warnings = append(d.Warnings, err.Error())
			attempts = append(attempts, store.Attempt{RequestID: reqID, TS: time.Now().UTC(),
				Provider: m.ProviderID, Model: m.ID, OK: false, ErrorClass: "quota", Error: err.Error()})
			continue
		}
		rel, ok := p.App.Limiter.Acquire("provider:"+target.Provider.ID, target.Provider.MaxConcurrency)
		if !ok {
			p.App.Limits.ReleaseProvider(target.Provider, limitEstimate)
			lastErr = fmt.Errorf("%s concurrency limit reached", target.Provider.Name)
			d.Warnings = append(d.Warnings, lastErr.Error())
			continue
		}
		releaseProv = syncOnce(rel)
		bodyUp, warns, err := codec.ToUpstream(parsed, target.Format, m.UpstreamID)
		if err != nil {
			releaseProv()
			p.App.Limits.ReleaseProvider(target.Provider, limitEstimate)
			lastErr = err
			attempts = append(attempts, store.Attempt{RequestID: reqID, TS: time.Now().UTC(),
				Provider: m.ProviderID, Model: m.ID, OK: false, ErrorClass: "translation", Error: err.Error()})
			continue
		}
		d.Warnings = append(d.Warnings, warns...)
		if _, need := needsReasoning.Load(m.ID); need && target.Format == core.FormatOpenAI {
			if fixed, ok := codec.AddEmptyReasoningContent(bodyUp); ok {
				bodyUp = fixed
			}
		}
		if target.Provider.Kind == "openrouter" {
			d.Warnings = append(d.Warnings, "OpenRouter alt sağlayıcı sırası onaylı listeye sabitlendi")
		}
		if cfg.Features.CacheMarkers && m.HasCap(core.CapCaching) {
			if target.Format == core.FormatAnthropic {
				if marked, added, err := codec.AddAnthropicCacheMarker(bodyUp, int64(m.Price.MinCacheTokens), parsed.EstTokens); err == nil && added {
					bodyUp = marked
					d.Warnings = append(d.Warnings, "eksik önbellek işareti eklendi (anthropic cache_control: ephemeral)")
				}
			} else if target.Provider.Kind == "dashscope" {
				d.Warnings = append(d.Warnings, "DashScope bağlam önbelleği otomatiktir; işaret eklenmedi")
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
		stopConn := func() {}
		if silent {
			// Yalnız bağlantı süresi sınırlanır; bağlandıktan sonraki yavaş yanıt kesilmez.
			ctx, cancel, stopConn = withConnectLimit(ctx, cancel)
		}
		sentEffort := false
		if target.Format == core.FormatOpenAI {
			if stripped, had := withoutReasoningEffort(bodyUp); had {
				if dropEffort[m.ID] {
					bodyUp = stripped
				} else {
					sentEffort = true
				}
			}
		}
		req, err := p.App.Registry.Build(ctx, target, parsed.Format, bodyUp, parsed.Stream)
		if err != nil {
			cancel()
			releaseProv()
			p.App.Limits.ReleaseProvider(target.Provider, limitEstimate)
			lastErr = err
			attempts = append(attempts, store.Attempt{RequestID: reqID, TS: time.Now().UTC(),
				Provider: m.ProviderID, Model: m.ID, OK: false, ErrorClass: "config", Error: err.Error()})
			continue
		}
		provider.ApplySessionHeader(req, target.Provider, core.ConversationKey(parsed))
		attemptStart := time.Now()
		resp, err := clientFor(allowPrivate).Do(req)
		stopConn()
		dur := time.Since(attemptStart).Milliseconds()
		if err == nil && resp != nil {
			if snap, ok := provider.SnapshotFromHeaders(resp.Header); ok {
				_ = p.App.Store.SetProviderLimit(target.Provider.ID, snap.JSON())
			}
		}
		if err != nil {
			connTimedOut := silent && errors.Is(context.Cause(ctx), errConnectTimeout)
			cancel()
			releaseProv()
			p.App.Limits.AdjustProvider(m.ProviderID, limitEstimate, 0)
			if r.Context().Err() != nil {
				// İstemci bağlantıyı kesti: sağlayıcıyı suçlama, yedeğe geçme.
				attempts = append(attempts, store.Attempt{RequestID: reqID, TS: attemptStart.UTC(),
					Provider: m.ProviderID, Model: m.ID, OK: false, ErrorClass: "client_cancelled", Error: err.Error(), DurationMS: dur})
				result.status = "cancelled"
				result.httpStatus = 499
				result.errMsg = "client disconnected"
				result.attempts = len(attempts)
				p.finish(w, parsed, pr, d, m, reqID, started, source, result, attempts)
				return
			}
			class := "transport"
			if errors.Is(err, context.DeadlineExceeded) || strings.Contains(strings.ToLower(err.Error()), "timeout") {
				class = "timeout"
			}
			if connTimedOut {
				class = "timeout"
				err = fmt.Errorf("no connection within %s", connectLimit)
			}
			p.markFailure(m.ID, class, err.Error())
			attempts = append(attempts, store.Attempt{RequestID: reqID, TS: attemptStart.UTC(),
				Provider: m.ProviderID, Model: m.ID, OK: false, ErrorClass: class, Error: err.Error(), DurationMS: dur})
			lastErr = err
			lastStatus = 504
			lastModel, lastTarget = m, target
			continue
		}
		if resp.StatusCode >= 400 {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
			resp.Body.Close()
			cancel()
			releaseProv()
			p.App.Limits.AdjustProvider(m.ProviderID, limitEstimate, 0)
			class, retry := classifyStatus(resp.StatusCode)
			msg := redactSecrets(providerErrorMessage(body))
			if resp.StatusCode == 400 && strings.Contains(msg, "reasoning_content") {
				// Düşünen model, önceki her asistan mesajında reasoning_content ister; başka modelle
				// verilmiş ya da istemcinin düşürdüğü mesajlar için boş değer ekleyip aynı modeli bir kez yeniden dene.
				needsReasoning.Store(m.ID, true)
				if !reasoningTried[m.ID] && target.Format == core.FormatOpenAI {
					reasoningTried[m.ID] = true
					attempts = append(attempts, store.Attempt{RequestID: reqID, TS: attemptStart.UTC(),
						Provider: m.ProviderID, Model: m.ID, OK: false, HTTPStatus: 400,
						ErrorClass: "reasoning_required", Error: msg, DurationMS: dur})
					i--
					continue
				}
				class, retry = "reasoning_required", true
			}
			if resp.StatusCode == 400 && sentEffort && strings.Contains(msg, "reasoning_effort") {
				// Sohbet şablonu bu değeri tanımıyor: alanı çıkarıp aynı modeli bir kez yeniden dene.
				dropEffort[m.ID] = true
				attempts = append(attempts, store.Attempt{RequestID: reqID, TS: attemptStart.UTC(),
					Provider: m.ProviderID, Model: m.ID, OK: false, HTTPStatus: 400,
					ErrorClass: "invalid_request", Error: msg, DurationMS: dur})
				i--
				continue
			}
			if ex, ok := classifyExhaustion(resp.StatusCode, resp.Header, msg, time.Now()); ok {
				ex.applyGoogle(body, time.Now())
				p.markExhausted(cfg, m, ex, msg)
				retry = true
			} else if retry {
				p.markFailure(m.ID, class, msg)
			}
			attempts = append(attempts, store.Attempt{RequestID: reqID, TS: attemptStart.UTC(),
				Provider: m.ProviderID, Model: m.ID, Server: resp.Header.Get("X-Provider"), OK: false,
				HTTPStatus: resp.StatusCode, ErrorClass: class, Error: msg, DurationMS: dur})
			lastStatus, lastBody, lastErr = resp.StatusCode, body, errors.New(msg)
			lastModel, lastTarget = m, target
			if (retry || silent) && i < len(d.Candidates)-1 {
				continue
			}
			result.status = "error"
			result.httpStatus, result.errMsg = clientError(resp.StatusCode, msg)
			if silent {
				result.silentExhausted(msg)
				result.clientMsg += exhaustedReason(d.Rejected, attempts)
			}
			result.attempts = len(attempts)
			p.finish(w, parsed, pr, d, m, reqID, started, source, result, attempts)
			return
		}

		// Success at the HTTP level.
		if parsed.Stream && !jsonErrorInsteadOfStream(resp) {
			if silent {
				// Başlıklar istemciye yazılmadan önce ilk SSE olayına bak: hata ise sessizce sıradakine geç.
				oldBody := resp.Body
				pk := peekFirstEvent(oldBody, peekLimit)
				if pk.Bad {
					_ = oldBody.Close()
					cancel()
					releaseProv()
					p.App.Limits.AdjustProvider(m.ProviderID, limitEstimate, 0)
					peekDur := time.Since(attemptStart).Milliseconds()
					if r.Context().Err() != nil {
						attempts = append(attempts, store.Attempt{RequestID: reqID, TS: attemptStart.UTC(),
							Provider: m.ProviderID, Model: m.ID, OK: false, ErrorClass: "client_cancelled", Error: pk.Msg, DurationMS: peekDur})
						result.status = "cancelled"
						result.httpStatus = 499
						result.errMsg = "client disconnected"
						result.attempts = len(attempts)
						p.finish(w, parsed, pr, d, m, reqID, started, source, result, attempts)
						return
					}
					msg := redactSecrets(pk.Msg)
					p.markBodyError(cfg, m, resp, "upstream", msg, pk.Prefix)
					attempts = append(attempts, store.Attempt{RequestID: reqID, TS: attemptStart.UTC(),
						Provider: m.ProviderID, Model: m.ID, Server: resp.Header.Get("X-Provider"), OK: false,
						HTTPStatus: resp.StatusCode, ErrorClass: "upstream", Error: msg, DurationMS: peekDur})
					lastStatus, lastErr = http.StatusBadGateway, errors.New(msg)
					lastModel, lastTarget = m, target
					continue
				}
				resp.Body = struct {
					io.Reader
					io.Closer
				}{io.MultiReader(bytes.NewReader(pk.Prefix), oldBody), oldBody}
			}
			p.streamSuccess(w, r, resp, cancel, parsed, pr, d, m, target, reqID, started, source, attemptStart, attempts)
			releaseProv()
			return
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		_ = resp.Body.Close()
		cancel()
		if err != nil {
			releaseProv()
			p.App.Limits.AdjustProvider(m.ProviderID, limitEstimate, 0)
			if r.Context().Err() != nil {
				attempts = append(attempts, store.Attempt{RequestID: reqID, TS: attemptStart.UTC(),
					Provider: m.ProviderID, Model: m.ID, OK: false, ErrorClass: "client_cancelled", Error: err.Error(), DurationMS: dur})
				result.status = "cancelled"
				result.httpStatus = 499
				result.errMsg = "client disconnected"
				result.attempts = len(attempts)
				p.finish(w, parsed, pr, d, m, reqID, started, source, result, attempts)
				return
			}
			p.markFailure(m.ID, "transport", err.Error())
			attempts = append(attempts, store.Attempt{RequestID: reqID, TS: attemptStart.UTC(),
				Provider: m.ProviderID, Model: m.ID, OK: false, ErrorClass: "transport", Error: err.Error(), DurationMS: dur})
			lastErr = err
			continue
		}
		if isErrorBody200(body) {
			// HTTP 200 ama gövde bir hata nesnesi: başarısız say, yedeğe geç, önbelleğe yazma.
			releaseProv()
			p.App.Limits.AdjustProvider(m.ProviderID, limitEstimate, 0)
			msg := redactSecrets(providerErrorMessage(body))
			p.markBodyError(cfg, m, resp, "upstream_error_body", msg, body)
			attempts = append(attempts, store.Attempt{RequestID: reqID, TS: attemptStart.UTC(),
				Provider: m.ProviderID, Model: m.ID, OK: false, HTTPStatus: resp.StatusCode,
				ErrorClass: "upstream_error_body", Error: msg, DurationMS: dur})
			lastStatus, lastBody, lastErr = http.StatusBadGateway, body, errors.New(msg)
			lastModel, lastTarget = m, target
			continue
		}
		usage, hasUsage := codec.UsageFromResponse(target.Format, body)
		if !hasUsage {
			usage = core.Usage{InputTokens: parsed.EstTokens, OutputTokens: int64(len([]rune(codec.ResponseText(target.Format, body)))/4) + 1}
		}
		p.App.Limits.AdjustProvider(m.ProviderID, limitEstimate, usage.Total())
		if codec.IsRefusal(target.Format, body) && i < len(d.Candidates)-1 {
			p.markRefusal(m.ID)
			attempts = append(attempts, store.Attempt{RequestID: reqID, TS: attemptStart.UTC(),
				Provider: m.ProviderID, Model: m.ID, OK: false, HTTPStatus: resp.StatusCode,
				ErrorClass: "refusal", Error: "provider refused; trying the next candidate", Usage: usage,
				DurationMS: dur})
			lastErr = errors.New("provider refusal")
			continue
		}
		outBody := body
		if target.Format != parsed.Format {
			outBody, err = codec.TranslateResponse(target.Format, parsed.Format, body, m.UpstreamID)
			if err != nil {
				lastErr = err
				attempts = append(attempts, store.Attempt{RequestID: reqID, TS: attemptStart.UTC(),
					Provider: m.ProviderID, Model: m.ID, OK: false, ErrorClass: "translation", Error: err.Error()})
				continue
			}
		}
		cost := core.ComputeCost(m.Price, usage, attemptStart)
		p.markSuccess(m.ID)
		attempts = append(attempts, store.Attempt{RequestID: reqID, TS: attemptStart.UTC(),
			Provider: m.ProviderID, Model: m.ID, Server: resp.Header.Get("X-Provider"), OK: true,
			HTTPStatus: resp.StatusCode, Usage: usage, Cost: cost.Total, DurationMS: dur})
		if i > 0 {
			_ = p.App.Engine.RebindAfterFailover(pr.ID, d.SessionID, d.Task, d.Tier, d.Effort, m.ID)
		}
		p.setDecisionHeaders(w, d, m, cost.Total, !hasUsage, len(attempts))
		w.Header().Set("X-LLM-Cache", "miss")
		ct := resp.Header.Get("Content-Type")
		if ct == "" {
			ct = "application/json"
		}
		w.Header().Set("Content-Type", ct)
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(outBody)
		if cfg.Features.ResponseCache {
			key := cacheKey(parsed.Format, pr.ID, d.ModelID, parsed.Raw)
			_ = p.App.Store.CachePut(key, d.ModelID, resp.StatusCode, ct, outBody, 10*time.Minute)
		}
		result.status = "ok"
		result.server = firstNonEmpty(resp.Header.Get("X-Provider"), resp.Header.Get("X-OpenRouter-Provider"), codec.ResponseProvider(body))
		if codec.IsRefusal(target.Format, body) {
			result.status = "refused"
		}
		result.httpStatus = resp.StatusCode
		result.usage = usage
		result.cost = cost
		result.attempts = len(attempts)
		result.estimated = !hasUsage
		result.respText = codec.ResponseText(target.Format, body)
		releaseProv()
		p.finish(w, parsed, pr, d, m, reqID, started, source, result, attempts)
		return
	}

	if lastErr == nil {
		lastErr = errors.New("no upstream candidate was attempted")
	}
	status := lastStatus
	if status == 0 {
		status = http.StatusBadGateway
	}
	msg := lastErr.Error()
	if len(lastBody) > 0 {
		msg = providerErrorMessage(lastBody)
	}
	_ = lastModel
	_ = lastTarget
	result.status = "error"
	result.httpStatus, result.errMsg = clientError(status, redactSecrets(msg))
	if silent {
		result.silentExhausted(redactSecrets(msg))
		result.clientMsg += exhaustedReason(d.Rejected, attempts)
	}
	result.attempts = len(attempts)
	p.finish(w, parsed, pr, d, lastModel, reqID, started, source, result, attempts)
}

// withoutReasoningEffort, OpenAI gövdesinden reasoning_effort alanını çıkarır.
func withoutReasoningEffort(body []byte) ([]byte, bool) {
	if !bytes.Contains(body, []byte(`"reasoning_effort"`)) {
		return body, false // büyük gövdeyi boşuna ayrıştırma
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(body, &obj) != nil {
		return body, false
	}
	if _, ok := obj["reasoning_effort"]; !ok {
		return body, false
	}
	delete(obj, "reasoning_effort")
	out, err := json.Marshal(obj)
	if err != nil {
		return body, false
	}
	return out, true
}

// attemptLabels: istek kaydındaki hata sınıfı -> istemciye söylenecek kısa etiket.
var attemptLabels = map[string]string{
	"parked": "beklemede", "quota": "kota/bakiye", "rate_limit": "hız sınırı",
	"upstream": "sunucu hatası", "upstream_error_body": "sunucu hatası",
	"upstream_auth": "erişim hatası", "timeout": "zaman aşımı", "transport": "bağlantı hatası",
	"invalid_request": "istek reddedildi", "reasoning_required": "istek reddedildi",
}

// exhaustedReason, elenen adayları ve denenen modellerin son hata sınıfını sayar.
// Model/sağlayıcı adı ve sağlayıcı metni taşımaz.
func exhaustedReason(rejected []string, attempts []store.Attempt) string {
	counts := router.ReasonCounts(rejected)
	last := map[string]string{}
	for _, a := range attempts {
		if !a.OK {
			last[a.Model] = a.ErrorClass
		}
	}
	for _, class := range last {
		label := attemptLabels[class]
		if label == "" {
			label = "diğer"
		}
		counts[label]++
	}
	if len(counts) == 0 {
		return ""
	}
	return " Neden: " + router.FormatCounts(counts) + "."
}

// needsReasoning, reasoning_content isteyen model kimliklerini hatırlar (süreç ömrü boyunca).
var needsReasoning sync.Map

func classifyStatus(code int) (string, bool) {
	switch {
	case code == 429:
		return "rate_limit", true
	case code == 408, code == 409, code == 425:
		return "timeout", true
	case code == 401, code == 403, code == 404:
		return "upstream_auth", true
	case code >= 500:
		return "upstream", true
	case code == 400, code == 413, code == 422:
		return "invalid_request", false
	default:
		return "upstream", false
	}
}

// clientError, upstream durum kodunu ve mesajını istemciye gösterilecek hâle
// getirir: 401/403 (sağlayıcı kimlik bilgisi reddi) istemciye 502 + genel mesaj
// olur; ayrıntı yalnız attempts günlüğünde kalır.
func clientError(status int, msg string) (int, string) {
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return http.StatusBadGateway, "upstream provider rejected credentials"
	}
	return status, msg
}

var secretRe = regexp.MustCompile(`(?i)(bearer\s+[A-Za-z0-9._\-]{8,}|\b(?:sk|pk|rk|gsk|xai|hf|ghp|key)[-_][A-Za-z0-9_\-*.]{6,}|AIza[A-Za-z0-9_\-]{10,})`)

// redactSecrets, hata mesajındaki anahtar benzeri parçaları siler.
func redactSecrets(s string) string {
	return secretRe.ReplaceAllString(s, "[redacted]")
}

// jsonErrorInsteadOfStream, akış istenmişken 200 ile düz JSON hata gövdesi gelip
// gelmediğine bakar. Okunan baytlar her durumda resp.Body'ye geri konur.
func jsonErrorInsteadOfStream(resp *http.Response) bool {
	if !strings.Contains(resp.Header.Get("Content-Type"), "application/json") {
		return false
	}
	br := bufio.NewReader(resp.Body)
	rest, isErr := io.Reader(br), false
	if b, _ := br.Peek(1); len(b) == 1 && b[0] == '{' { // yanlış etiketlenmiş SSE "data:" ile başlar
		body, _ := io.ReadAll(io.LimitReader(br, 2<<20))
		rest, isErr = io.MultiReader(bytes.NewReader(body), br), isErrorBody200(body)
	}
	resp.Body = struct {
		io.Reader
		io.Closer
	}{rest, resp.Body}
	return isErr
}

// isErrorBody200, HTTP 200 gövdesinin yalnızca bir üst düzey "error" nesnesi
// taşıyıp kullanım/içerik içermediğini söyler.
func isErrorBody200(body []byte) bool {
	var m map[string]json.RawMessage
	if json.Unmarshal(body, &m) != nil {
		return false
	}
	e, ok := m["error"]
	if !ok || len(e) == 0 || e[0] != '{' {
		return false
	}
	for _, k := range []string{"usage", "choices", "content", "candidates", "output", "usageMetadata"} {
		if _, has := m[k]; has {
			return false
		}
	}
	return true
}

func providerErrorMessage(body []byte) string {
	var m struct {
		Error struct {
			Message string `json:"message"`
			Type    string `json:"type"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &m) == nil {
		if m.Error.Message != "" {
			return m.Error.Message
		}
		if m.Message != "" {
			return m.Message
		}
	}
	s := strings.TrimSpace(string(body))
	if len(s) > 400 {
		s = s[:400] + "…"
	}
	if s == "" {
		s = "upstream error"
	}
	return s
}

func (p *Proxy) markFailure(modelID, class, msg string) {
	failures, until, last, _ := p.App.Store.Health(modelID)
	failures++
	if failures >= 3 {
		// Süren daha uzun bir bekleme (kota/bakiye) kısaltılmaz.
		if t := time.Now().Add(failureBackoff(failures, maxFailureCooldown)); t.After(until) {
			until, last = t, ""
		}
	}
	note := class + ": " + msg
	if until.After(time.Now()) && isParkError(last) {
		note = last // süren bekleme hâlâ tükenmeden; nedeni silinmesin
	}
	p.App.Store.SetHealth(modelID, failures, until, note)
	if failures >= 3 {
		p.App.Bus.Publish("health", map[string]any{"model": modelID, "failures": failures, "until": until})
	}
}

func (p *Proxy) markRefusal(modelID string) {
	// Policy refusals are not outages; they do not trigger the cooldown.
}

func (p *Proxy) markSuccess(modelID string) {
	p.App.Store.SetHealth(modelID, 0, time.Time{}, "")
}

func (p *Proxy) streamSuccess(w http.ResponseWriter, r *http.Request, resp *http.Response, cancel context.CancelFunc,
	parsed *core.ChatRequest, pr *Principal, d *core.Decision, m core.Model, target provider.Target,
	reqID string, started time.Time, source string, attemptStart time.Time, attempts []store.Attempt) {
	defer cancel()
	defer resp.Body.Close()
	// Pre-stream cost is an estimate; the final amount is recorded after usage.
	est := core.ComputeCost(m.Price, core.Usage{InputTokens: parsed.EstTokens, OutputTokens: d.Estimate.OutputTokens}, attemptStart)
	p.setDecisionHeaders(w, d, m, est.Total, true, len(attempts)+1)
	w.Header().Set("X-LLM-Cache", "miss")
	ct := resp.Header.Get("Content-Type")
	if ct == "" || !strings.Contains(ct, "event-stream") {
		if parsed.Format == core.FormatAnthropic {
			ct = "text/event-stream; charset=utf-8"
		} else if ct == "" {
			ct = "text/event-stream; charset=utf-8"
		}
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(resp.StatusCode)
	flush := sseFlush(w)
	flush()
	var dst io.Writer = w
	var hb *heartbeatWriter
	if source == "internet" {
		hb = &heartbeatWriter{w: w, flush: flush}
		hb.start()
		dst = hb
	}
	st, err := codec.RelayStream(dst, resp.Body, target.Format, parsed.Format, m.UpstreamID, func() {
		if hb != nil {
			hb.Flush()
		} else {
			flush()
		}
	})
	if hb != nil {
		hb.stop()
	}
	dur := time.Since(attemptStart).Milliseconds()
	usage := st.Usage
	sawUsage := st.SawUsage
	if usage.InputTokens == 0 && usage.CacheReadTokens == 0 && usage.CacheWriteTokens == 0 {
		usage.InputTokens = parsed.EstTokens
	}
	if usage.OutputTokens == 0 {
		usage.OutputTokens = int64(len([]rune(st.Text))/4) + 1
	}
	cost := core.ComputeCost(m.Price, usage, attemptStart)
	p.App.Limits.AdjustProvider(m.ProviderID, parsed.EstTokens+limitOutputEstimate(parsed, p.App.Config().Routing.OutputReserveTokens), usage.Total())
	status := "ok"
	class := ""
	if st.Refusal {
		status = "refused"
		class = "refusal"
	}
	if st.Error != "" {
		status = "error"
		class = "upstream"
	}
	if err != nil {
		if r.Context().Err() != nil {
			status = "cancelled"
		} else {
			status = "error"
			class = "transport"
		}
	}
	if class != "" && class != "refusal" {
		p.markFailure(m.ID, class, firstNonEmpty(st.Error, errString(err)))
	} else if status == "ok" {
		p.markSuccess(m.ID)
		if m.ID != d.Candidates[0].ModelID {
			_ = p.App.Engine.RebindAfterFailover(pr.ID, d.SessionID, d.Task, d.Tier, d.Effort, m.ID)
		}
	}
	attempts = append(attempts, store.Attempt{RequestID: reqID, TS: attemptStart.UTC(),
		Provider: m.ProviderID, Model: m.ID, Server: resp.Header.Get("X-Provider"), OK: status == "ok",
		HTTPStatus: resp.StatusCode, ErrorClass: class, Error: firstNonEmpty(st.Error, errString(err)),
		Usage: usage, Cost: cost.Total, DurationMS: dur})
	result := execResult{status: status, httpStatus: resp.StatusCode, usage: usage, cost: cost, headersSent: true, server: firstNonEmpty(resp.Header.Get("X-Provider"), resp.Header.Get("X-OpenRouter-Provider")),
		errMsg: firstNonEmpty(st.Error, errString(err)), attempts: len(attempts), estimated: !sawUsage,
		respText: st.Text}
	p.finish(w, parsed, pr, d, m, reqID, started, source, result, attempts)
}

func (p *Proxy) finish(w http.ResponseWriter, parsed *core.ChatRequest, pr *Principal, d *core.Decision,
	m core.Model, reqID string, started time.Time, source string, res execResult, attempts []store.Attempt) {
	cfg := p.App.Config()
	p.App.Limits.AdjustPerson(pr.ID, parsed.EstTokens+limitOutputEstimate(parsed, cfg.Routing.OutputReserveTokens), res.usage.Total())
	if res.status == "error" && res.httpStatus >= 400 && !res.headersSent {
		// Nothing has been written by the caller yet.
		retry := 0
		if res.httpStatus == 429 {
			retry = 30
		}
		p.setDecisionHeaders(w, d, m, res.cost.Total, true, res.attempts)
		WriteError(w, parsed.Format, res.httpStatus, firstNonEmpty(res.clientCode, "upstream_error"), firstNonEmpty(res.clientMsg, res.errMsg), retry)
	} else if res.status == "error" && res.httpStatus == 0 {
		WriteError(w, parsed.Format, 502, "upstream_error", res.errMsg, 0)
	}
	rec := p.baseRecord(d, m, pr, reqID, started, parsed)
	if m.ID != "" {
		rec.Model = m.ID
		rec.Provider = m.ProviderID
		rec.UpstreamModel = m.UpstreamID
	}
	rec.Source = source
	rec.Status = res.status
	rec.HTTPStatus = res.httpStatus
	rec.Usage = res.usage
	rec.Cost = res.cost
	rec.Cost.Currency = "USD"
	rec.DurationMS = time.Since(started).Milliseconds()
	rec.CacheHit = res.usage.CacheReadTokens > 0
	rec.Attempts = len(attempts)
	rec.EstimateUSD = d.Estimate.ColdUSD
	rec.Server = res.server
	rec.Error = res.errMsg
	if res.estimated {
		rec.Cost.Estimated = true
	}
	if res.status == "error" || res.status == "refused" {
		rec.Error = firstNonEmpty(rec.Error, res.status)
	}
	rec.BaselineUSD = baselineCost(cfg, res.usage, m, started)
	// Store baseline in the record's estimate field? It has its own column; the
	// store API reads EstimateUSD for baseline in this version, so keep both
	// values explicit in the log by using Cost.Total and a metadata field.
	if cfg.Logging.ContentOptIn && pr.Owner && len(parsed.Raw) > 0 {
		body := []byte(res.respText)
		if len(body) > 0 {
			ttl := time.Duration(cfg.Logging.ContentMinutes) * time.Minute
			if ttl <= 0 {
				ttl = 60 * time.Minute
			}
			if err := p.App.Store.SaveContent(reqID, d.SessionID, pr.ID, parsed.Raw, body, ttl); err == nil {
				rec.ContentStored = true
			}
		}
	}
	for _, a := range attempts {
		_ = p.App.Store.InsertAttempt(a)
	}
	if err := p.App.Store.InsertRequest(rec); err != nil {
		p.App.Store.Audit("router", "record_error", err.Error())
	}
	p.App.Bus.Publish("request", rec)
}

// limit-only build: monetary budget events are intentionally not emitted.

func baselineCost(cfg *config.Config, u core.Usage, actual core.Model, at time.Time) float64 {
	if cfg.Routing.BaselineModel == "" || cfg.Routing.BaselineModel == actual.ID {
		return 0
	}
	m, ok := cfg.Model(cfg.Routing.BaselineModel)
	if !ok {
		return 0
	}
	if u.Total() == 0 {
		return 0
	}
	return core.ComputeCost(m.Price, u, at).Total
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

type heartbeatWriter struct {
	mu    sync.Mutex
	w     io.Writer
	flush func()
	quit  chan struct{}
	done  chan struct{}
	once  sync.Once
}

func (h *heartbeatWriter) start() {
	h.quit = make(chan struct{})
	h.done = make(chan struct{})
	go func() {
		defer close(h.done)
		t := time.NewTicker(20 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-h.quit:
				return
			case <-t.C:
				h.mu.Lock()
				_, _ = io.WriteString(h.w, ": keepalive\n\n")
				h.flush()
				h.mu.Unlock()
			}
		}
	}()
}

func (h *heartbeatWriter) stop() {
	h.once.Do(func() { close(h.quit) })
	if h.done != nil {
		<-h.done // goroutine bitmeden dönme: yazma yarışı olmasın
	}
}

func (h *heartbeatWriter) Write(p []byte) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.w.Write(p)
}

func (h *heartbeatWriter) Flush() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.flush()
}

func syncOnce(f func()) func() {
	var called bool
	return func() {
		if !called {
			called = true
			f()
		}
	}
}
