package tui

import (
	"context"
	"errors"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/tekinaltun/llm-router/internal/cli"
)

func TestConfigEventTriggersRefresh(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	hh.goTab(tabKeys)
	api.reset()
	hh.send(eventMsg{typ: "config"})
	if api.count("People") != 1 {
		t.Fatalf("config event must refresh the visible tab: %v", api.calls)
	}
	api.reset()
	hh.send(eventMsg{typ: "health"})
	if api.count("People") != 1 {
		t.Fatalf("health event: %v", api.calls)
	}
	api.reset()
	hh.send(eventMsg{typ: "request", data: mustJSON(req("x", "ok", "m", "k", 0))})
	if api.count("People") != 1 {
		t.Fatalf("request event on keys tab: %v", api.calls)
	}
	api.reset()
	hh.send(eventMsg{typ: "hello"})
	if len(api.calls) != 0 {
		t.Fatalf("hello must not refresh: %v", api.calls)
	}
	// panoda aynı olay panonun verisini yeniler
	hh.goTab(tabDash)
	api.reset()
	hh.send(eventMsg{typ: "config"})
	if api.count("Overview") != 1 || api.count("Providers") != 1 || api.count("Models") != 1 {
		t.Fatalf("dashboard refresh: %v", api.calls)
	}
	// istekler sekmesinde request olayı yeniden çekmez, listeye ekler
	hh.goTab(tabRequests)
	api.reset()
	hh.send(eventMsg{typ: "request", data: mustJSON(req("live-1", "ok", "m", "k", 0))})
	if len(api.calls) != 0 || hh.m.rqView()[0].ID != "live-1" {
		t.Fatalf("live insert must not refetch: %v", api.calls)
	}
}

// Olay patlaması tek yenilemeye birleşir (debounce).
func TestEventBurstIsCoalesced(t *testing.T) {
	api := richAPI()
	hh := newHarness(t, api, 120, 35)
	hh.goTab(tabKeys)
	api.reset()
	var ticks []tea.Cmd
	m := hh.m
	for i := 0; i < 20; i++ {
		var cmd tea.Cmd
		m, cmd = m.update(eventMsg{typ: []string{"config", "health", "request"}[i%3], data: mustJSON(req("b", "ok", "m", "k", 0))})
		if cmd != nil {
			ticks = append(ticks, cmd)
		}
	}
	if len(ticks) != 1 {
		t.Fatalf("20 events must schedule a single timer, got %d", len(ticks))
	}
	if len(api.calls) != 0 {
		t.Fatal("nothing may be fetched before the timer fires")
	}
	hh.m = m
	hh.run(ticks[0])
	if api.count("People") != 1 {
		t.Fatalf("burst must cause exactly one refresh: %v", api.calls)
	}
	// uçuştaki yenileme sırasında gelen olay: bittikten sonra tek ek yenileme
	api.reset()
	m = hh.m
	var cmd tea.Cmd
	m, cmd = m.update(eventMsg{typ: "config"}) // sayaç kurulur
	m.inflight = 1                             // bir yenileme sürüyor
	m, _ = m.update(refreshTick{})
	if !m.again || len(api.calls) != 0 {
		t.Fatalf("a refresh in flight must defer the next one (again=%v calls=%v)", m.again, api.calls)
	}
	_ = cmd
	hh.m = m
	hh.send(peopleMsg{v: hh.m.people}) // uçuştaki istek döndü
	if api.count("People") != 1 {
		t.Fatalf("deferred refresh must run once: %v", api.calls)
	}
}

// akış: bağlan, olay al, kop, yeniden bağlan; model yeniden bağlanınca yeniler.
func TestStreamReconnectRefreshes(t *testing.T) {
	api := richAPI()
	first := make(chan cli.Event, 4)
	second := make(chan cli.Event, 4)
	calls := 0
	api.events = func(ctx context.Context) (<-chan cli.Event, error) {
		calls++
		switch calls {
		case 1:
			return first, nil
		case 2:
			return nil, errors.New("connection refused") // ilk yeniden bağlanma denemesi başarısız
		}
		return second, nil
	}
	out := make(chan tea.Msg, 32)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go runStream(ctx, api, func(m tea.Msg) { out <- m }, streamOpts{min: time.Millisecond, max: 4 * time.Millisecond})

	next := func() tea.Msg {
		select {
		case m := <-out:
			return m
		case <-time.After(3 * time.Second):
			t.Fatal("stream message timeout")
		}
		return nil
	}
	if s, ok := next().(streamMsg); !ok || !s.connected || s.reconnected {
		t.Fatalf("first message must be the initial connect: %#v", s)
	}
	first <- cli.Event{Type: "config", Data: []byte(`{}`)}
	if e, ok := next().(eventMsg); !ok || e.typ != "config" {
		t.Fatalf("event relay: %#v", e)
	}
	close(first) // akış koptu
	if s, ok := next().(streamMsg); !ok || s.connected {
		t.Fatalf("drop must report disconnected: %#v", s)
	}
	if s, ok := next().(streamMsg); !ok || s.connected || s.err == nil {
		t.Fatalf("failed reconnect attempt: %#v", s)
	}
	rc, ok := next().(streamMsg)
	if !ok || !rc.connected || !rc.reconnected {
		t.Fatalf("reconnect: %#v", rc)
	}
	second <- cli.Event{Type: "request", Data: mustJSON(req("z", "ok", "m", "k", 0))}
	if e, ok := next().(eventMsg); !ok || e.typ != "request" {
		t.Fatalf("event after reconnect: %#v", e)
	}

	// model: kopma göstergesi, yeniden bağlanınca bir yenileme
	hh := newHarness(t, richAPI(), 120, 35)
	hh.goTab(tabKeys)
	hh.send(streamMsg{connected: false})
	hh.mustContain("yeniden bağlanıyor")
	hh.api.reset()
	hh.send(rc)
	hh.mustContain("● bağlı")
	if hh.api.count("People") != 1 {
		t.Fatalf("reconnect must refresh: %v", hh.api.calls)
	}
	// ilk bağlanma (reconnected=false) ek yenileme yapmaz
	hh.api.reset()
	hh.send(streamMsg{connected: true})
	if len(hh.api.calls) != 0 {
		t.Fatalf("initial connect must not refresh: %v", hh.api.calls)
	}
}

func TestStreamStopsOnLoginError(t *testing.T) {
	api := richAPI()
	api.events = func(ctx context.Context) (<-chan cli.Event, error) {
		return nil, &cli.LoginError{Msg: "no credentials"}
	}
	out := make(chan tea.Msg, 4)
	done := make(chan struct{})
	go func() {
		runStream(context.Background(), api, func(m tea.Msg) { out <- m }, streamOpts{min: time.Millisecond})
		close(done)
	}()
	select {
	case m := <-out:
		if s, ok := m.(streamMsg); !ok || !s.lost {
			t.Fatalf("login error must report a lost session: %#v", m)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no message")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("stream loop must stop after a login error")
	}
}

func TestStreamCancel(t *testing.T) {
	api := richAPI()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		runStream(ctx, api, func(tea.Msg) {}, streamOpts{min: time.Millisecond})
		close(done)
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("runStream must return on cancel")
	}
}
