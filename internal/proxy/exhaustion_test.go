package proxy

import (
	"net/http"
	"testing"
	"time"
)

func TestClassifyExhaustion(t *testing.T) {
	now := time.Date(2026, 12, 18, 15, 40, 0, 0, time.UTC)
	google := "You exceeded your current quota, please check your plan and billing details. For more information head to the docs. * Quota exceeded for metric: generativelanguage.googleapis.com/generate_content_free_tier_requests, limit: 20"
	retryAfter := func(v string) http.Header { return http.Header{"Retry-After": {v}} }
	none := time.Time{}
	cases := []struct {
		name    string
		status  int
		h       http.Header
		msg     string
		ok      bool
		account bool
		kind    string
		until   time.Time
		exact   bool
	}{
		{"commandcode kredi", 429, nil, "You have insufficient credits to make this request. Please purchase more credits to continue using the service.", true, true, "balance", none, false},
		{"alibaba token-plan", 429, nil, "Your token-plan 1-month quota has been exhausted. The quota will reset at 12-18 16:00:00 UTC.", true, true, "quota", time.Date(2026, 12, 18, 16, 0, 0, 0, time.UTC), true},
		{"google süresiz", 429, nil, google, true, false, "quota", none, false},
		{"google süreli", 429, nil, google + ". Please retry in 34.2s.", true, false, "quota", now.Add(34200 * time.Millisecond), false},
		{"akış içi google", 200, nil, google, true, false, "quota", none, false},
		{"openrouter ücretsiz", 429, nil, "Rate limit exceeded: free-models-per-day. Add 10 credits to unlock 1000 free model requests per day", true, true, "quota", none, false},
		{"openrouter dakikalık", 429, nil, "Rate limit exceeded: free-models-per-min. ", true, true, "rate", none, false},
		{"402", 402, nil, "upstream error", true, true, "balance", none, false},
		{"403 bakiye", 403, nil, "Insufficient balance", true, true, "balance", none, false},
		{"düz 429", 429, retryAfter("30"), "slow down", true, false, "rate", now.Add(30 * time.Second), false},
		{"429 tarih başlığı", 429, retryAfter("Fri, 18 Dec 2026 15:45:00 GMT"), "slow down", true, false, "rate", now.Add(5 * time.Minute), false},
		{"mesaj başlığı yener", 429, retryAfter("30"), "Please try again in 7m12.5s.", true, false, "rate", now.Add(7*time.Minute + 12500*time.Millisecond), false},
		{"milisaniye", 429, nil, "try again in 450ms", true, false, "rate", now.Add(450 * time.Millisecond), false},
		{"tam tarih", 429, nil, "limit will reset at 2026-12-20 10:30", true, false, "rate", time.Date(2026, 12, 20, 10, 30, 0, 0, time.UTC), true},
		{"tam tarih Z", 429, nil, "resets 2026-12-20T10:30:05Z", true, false, "rate", time.Date(2026, 12, 20, 10, 30, 5, 0, time.UTC), true},
		{"saat farkı artı", 429, nil, "resets at 2026-12-18T19:30:00+03:00", true, false, "rate", now.Add(50 * time.Minute), true},
		{"saat farkı eksi", 429, nil, "resets at 2026-12-18T11:30:00.123-05:00.", true, false, "rate", now.Add(50 * time.Minute), true},
		{"saat farkı bitişik", 429, nil, "resets at 2026-12-18 19:30 +0300", true, false, "rate", now.Add(50 * time.Minute), true},
		{"UTC yazılı", 429, nil, "resets at 2026-12-18 16:30:00 UTC", true, false, "rate", now.Add(50 * time.Minute), true},
		{"sözcükle dakika", 429, nil, "Please retry in 5 minutes.", true, false, "rate", now.Add(5 * time.Minute), false},
		{"sözcükle gün", 429, nil, "try again in 2 days", true, false, "rate", now.Add(48 * time.Hour), false},
		{"sözcükle bileşik", 429, nil, "Try again in 1 hour and 30 mins, or upgrade", true, false, "rate", now.Add(90 * time.Minute), false},
		{"kısaltma", 429, nil, "retry in 2hrs 10 sec", true, false, "rate", now.Add(2*time.Hour + 10*time.Second), false},
		{"tanınmayan birim", 429, retryAfter("30"), "retry in 5 months", true, false, "rate", now.Add(30 * time.Second), false},
		{"yıl dönümü", 429, nil, "reset at 01-01 00:00:00 UTC", true, false, "rate", time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), true},
		{"geçmiş zaman", 429, nil, "reset at 2026-12-18 10:00:00", true, false, "rate", none, false},
		{"çok uzak", 429, nil, "reset at 2027-12-18 10:00:00", true, false, "rate", none, false},

		{"geçersiz istek", 400, nil, "Invalid input: expected 1", false, false, "", none, false},
		{"yoğunluk", 503, nil, "This model is currently experiencing high demand. Please try again later.", false, false, "", none, false},
		{"413 büyük istek", 413, nil, "Request too large for model x on tokens per minute (TPM): Limit 8000, Requested 30000", false, false, "", none, false},
		{"429 büyük istek", 429, nil, "Request too large for model x on tokens per minute (TPM): Limit 8000, Requested 30000", false, false, "", none, false},
	}
	for _, c := range cases {
		ex, ok := classifyExhaustion(c.status, c.h, c.msg, now)
		if ok != c.ok {
			t.Errorf("%s: ok=%v", c.name, ok)
			continue
		}
		if ok && (ex.account != c.account || ex.kind != c.kind || !ex.until.Equal(c.until) || ex.exact != c.exact) {
			t.Errorf("%s: %+v", c.name, ex)
		}
	}
}

func TestFailureBackoff(t *testing.T) {
	for failures, want := range map[int]time.Duration{3: time.Minute, 5: 4 * time.Minute, 7: 15 * time.Minute, 340: 15 * time.Minute} {
		if got := failureBackoff(failures, maxFailureCooldown); got != want {
			t.Errorf("%d hata: %v, beklenen %v", failures, got, want)
		}
	}
}
