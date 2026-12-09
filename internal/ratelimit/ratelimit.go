package ratelimit

import (
	"sync"
	"time"
)

type bucket struct {
	tokens float64
	last   time.Time
}

type failState struct {
	count int
	first time.Time
	until time.Time
}

type Limiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	fails   map[string]*failState
	nonces  map[string]time.Time
	sems    map[string]*semState
}

type semState struct {
	ch  chan struct{}
	cap int
}

// minNonceTTL: imza zaman penceresi (±5 dk = 10 dk) kadar ya da daha uzun
// tutulmalı; yoksa pencere içinde tekrar oynatma mümkün olur.
const minNonceTTL = 12 * time.Minute

func New() *Limiter {
	return &Limiter{buckets: map[string]*bucket{}, fails: map[string]*failState{}, nonces: map[string]time.Time{}, sems: map[string]*semState{}}
}

// Allow implements a per-key token bucket (requests per minute). A zero or
// negative limit means unlimited.
func (l *Limiter) Allow(key string, perMinute int) bool {
	if perMinute <= 0 {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	cap := float64(perMinute)
	b, ok := l.buckets[key]
	if !ok {
		l.buckets[key] = &bucket{tokens: cap - 1, last: time.Now()}
		return true
	}
	elapsed := time.Since(b.last).Seconds()
	b.tokens += elapsed * cap / 60
	if b.tokens > cap {
		b.tokens = cap
	}
	b.last = time.Now()
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// Acquire limits concurrency for a key. The returned release function must be
// called exactly once.
func (l *Limiter) Acquire(key string, max int) (func(), bool) {
	if max <= 0 {
		return func() {}, true
	}
	l.mu.Lock()
	st, ok := l.sems[key]
	if !ok || st.cap != max {
		// Limit değişti: yeni kanal; eski sahipler kendi kanallarını boşaltır.
		st = &semState{ch: make(chan struct{}, max), cap: max}
		l.sems[key] = st
	}
	sem := st.ch
	l.mu.Unlock()
	select {
	case sem <- struct{}{}:
		var once sync.Once
		return func() { once.Do(func() { <-sem }) }, true
	default:
		return nil, false
	}
}

// FailAuth records an invalid key attempt and returns whether the source is
// temporarily banned. Five failures in 15 minutes bans for 15 minutes.
func (l *Limiter) FailAuth(ip string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	f, ok := l.fails[ip]
	if !ok || now.Sub(f.first) > 15*time.Minute {
		f = &failState{count: 0, first: now}
		l.fails[ip] = f
	}
	if now.Before(f.until) {
		return true, time.Until(f.until)
	}
	f.count++
	if f.count >= 5 {
		f.until = now.Add(15 * time.Minute)
		f.count = 0
		f.first = now
		return true, 15 * time.Minute
	}
	return false, 0
}

func (l *Limiter) Banned(ip string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	f, ok := l.fails[ip]
	if ok && time.Now().Before(f.until) {
		return true, time.Until(f.until)
	}
	return false, 0
}

// AcceptNonce records a signed-request nonce once. Replays return false.
func (l *Limiter) AcceptNonce(key string, ttl time.Duration) bool {
	if ttl < minNonceTTL {
		ttl = minNonceTTL
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if t, ok := l.nonces[key]; ok && now.Sub(t) < ttl {
		return false
	}
	l.nonces[key] = now
	return true
}

func (l *Limiter) Cleanup() {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := time.Now().Add(-30 * time.Minute)
	for k, b := range l.buckets {
		if b.last.Before(cutoff) {
			delete(l.buckets, k)
		}
	}
	for k, f := range l.fails {
		if f.first.Before(cutoff) && time.Now().After(f.until) {
			delete(l.fails, k)
		}
	}
	for k, st := range l.sems {
		if len(st.ch) == 0 {
			delete(l.sems, k)
		}
	}
	for k, t := range l.nonces {
		if t.Before(cutoff) {
			delete(l.nonces, k)
		}
	}
}
