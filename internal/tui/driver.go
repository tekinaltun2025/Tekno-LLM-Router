package tui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// KeyMsg, tuş adından ("enter", "esc", "tab", "shift+tab", "up", "down", "left", "right",
// "shift+up", "shift+down", "pgup", "pgdown", "home", "end", "space", "backspace", "ctrl+u",
// "ctrl+c" ya da tek bir yazdırılabilir karakter) tuş iletisi üretir.
func KeyMsg(k string) tea.KeyPressMsg {
	named := map[string]tea.KeyPressMsg{
		"enter":      {Code: tea.KeyEnter},
		"esc":        {Code: tea.KeyEscape},
		"tab":        {Code: tea.KeyTab},
		"shift+tab":  {Code: tea.KeyTab, Mod: tea.ModShift},
		"up":         {Code: tea.KeyUp},
		"down":       {Code: tea.KeyDown},
		"left":       {Code: tea.KeyLeft},
		"right":      {Code: tea.KeyRight},
		"shift+up":   {Code: tea.KeyUp, Mod: tea.ModShift},
		"shift+down": {Code: tea.KeyDown, Mod: tea.ModShift},
		"pgup":       {Code: tea.KeyPgUp},
		"pgdown":     {Code: tea.KeyPgDown},
		"home":       {Code: tea.KeyHome},
		"end":        {Code: tea.KeyEnd},
		"space":      {Code: tea.KeySpace, Text: " "},
		"backspace":  {Code: tea.KeyBackspace},
		"ctrl+u":     {Code: 'u', Mod: tea.ModCtrl},
		"ctrl+c":     {Code: 'c', Mod: tea.ModCtrl},
	}
	if m, ok := named[k]; ok {
		return m
	}
	r := []rune(k)
	if len(r) != 1 {
		panic("tui.KeyMsg: unknown key " + k)
	}
	return tea.KeyPressMsg{Code: r[0], Text: k}
}

// Driver, modeli terminal olmadan sürer (uçuştan uca testler): komutları eşzamanlı
// çalıştırır, ekranı düz metin olarak verir. Eşzamanlı kullanıma açıktır (olay
// akışı ayrı bir gorutinden ileti yollar).
type Driver struct {
	mu   sync.Mutex
	m    Model
	Quit bool
}

// NewDriver, w×h boyutunda bir model kurar; gecikmeli iletiler (olay birleştirme)
// kısa sürede, durum satırı sayaçları hiç tetiklenmez.
func NewDriver(ctx context.Context, o Options, w, h int) *Driver {
	m := New(ctx, o)
	m.tick = func(d time.Duration, f func(time.Time) tea.Msg) tea.Cmd {
		if d >= time.Second {
			return nil
		}
		return func() tea.Msg { return f(time.Now()) }
	}
	m.w, m.h = w, h
	return &Driver{m: m}
}

// Start, ilk veri yüklemesini çalıştırır.
func (d *Driver) Start() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.run(d.m.Init())
}

// Subscribe, sunucu olay akışına bağlanır (Run'daki gibi) ve olayları modele iletir.
func (d *Driver) Subscribe(ctx context.Context) {
	go runStream(ctx, d.m.api, d.Send, streamOpts{min: 20 * time.Millisecond, max: 200 * time.Millisecond})
}

func (d *Driver) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	switch x := msg.(type) {
	case nil:
	case tea.BatchMsg:
		for _, c := range x {
			d.run(c)
		}
	case tea.QuitMsg:
		d.Quit = true
	default:
		if ty := strings.TrimPrefix(typeName(msg), "*"); strings.HasPrefix(ty, "tea.") {
			return // terminal iletileri (panoya yazma vb.)
		}
		m, c := d.m.update(msg)
		d.m = m
		d.run(c)
	}
}

// Send, bir iletiyi modele verir ve döndürdüğü komutları çalıştırır.
func (d *Driver) Send(msg tea.Msg) {
	d.mu.Lock()
	defer d.mu.Unlock()
	m, c := d.m.update(msg)
	d.m = m
	d.run(c)
}

// Press, tuşları sırayla iletir.
func (d *Driver) Press(keys ...string) {
	for _, k := range keys {
		d.Send(KeyMsg(k))
	}
}

// Type, metni karakter karakter yazar.
func (d *Driver) Type(s string) {
	for _, r := range s {
		d.Send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

// Text, ekranın düz metin hâlidir.
func (d *Driver) Text() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	ls := d.m.Lines()
	for i := range ls {
		ls[i] = ansi.Strip(ls[i])
	}
	return strings.Join(ls, "\n")
}

// Wait, ekran metni koşulu sağlayana dek (en çok timeout) bekler.
func (d *Driver) Wait(cond func(text string) bool, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond(d.Text()) {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return cond(d.Text())
}

func typeName(v any) string { return fmt.Sprintf("%T", v) }
