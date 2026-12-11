package tui

import (
	"context"
	"errors"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/tekinaltun/llm-router/internal/cli"
	"github.com/tekinaltun/llm-router/internal/cli/chart"
)

// Run, tam ekran arayüzü çalıştırır (cli.Env.TUI olarak cmd/llm-router verir).
// Terminal alt ekrana geçer; çıkışta eski hâline döner.
func Run(ctx context.Context, p cli.TUIParams) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cwd, _ := os.Getwd()
	m := New(ctx, Options{Cwd: cwd,
		API: p.Client, Version: p.Version, BaseURL: p.BaseURL, ConfigPath: p.ConfigPath, DataDir: p.DataDir,
		LoginMethod: p.LoginMethod, Lang: p.Lang, LangFixed: p.LangFixed, Me: p.Me,
		Color: chart.NewStyle(true, p.Getenv).Enabled,
	})
	var opts []tea.ProgramOption
	opts = append(opts, tea.WithContext(ctx))
	if p.Stdin != nil {
		opts = append(opts, tea.WithInput(p.Stdin))
	}
	if p.Stdout != nil {
		opts = append(opts, tea.WithOutput(p.Stdout))
	}
	prog := tea.NewProgram(m, opts...)
	go runStream(ctx, p.Client, prog.Send, streamOpts{min: time.Second, max: 15 * time.Second})
	_, err := prog.Run()
	cancelled := ctx.Err() != nil // SIGTERM vb. ile dışarıdan iptal
	cancel()
	if errors.Is(err, tea.ErrInterrupted) || errors.Is(err, context.Canceled) || (cancelled && errors.Is(err, tea.ErrProgramKilled)) {
		return nil
	}
	return err
}

type streamOpts struct{ min, max time.Duration }

// runStream, tek bir SSE aboneliğini sürdürür: kopunca üstel bekleyerek yeniden
// bağlanır; yeniden bağlanınca model bir yenileme başlatır. Oturum yenilenemezse
// (LoginError) durur ve bunu bildirir. ctx iptal edilince döner.
func runStream(ctx context.Context, api API, send func(tea.Msg), o streamOpts) {
	if o.min <= 0 {
		o.min = time.Second
	}
	if o.max < o.min {
		o.max = o.min
	}
	backoff := o.min
	first := true
	wait := func() bool {
		t := time.NewTimer(backoff)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
		}
		backoff = min(backoff*2, o.max)
		return true
	}
	for ctx.Err() == nil {
		ch, err := api.Events(ctx)
		if err != nil {
			var le *cli.LoginError
			if errors.As(err, &le) {
				send(streamMsg{lost: true, err: err})
				return
			}
			send(streamMsg{connected: false, err: err})
			if !wait() {
				return
			}
			continue
		}
		send(streamMsg{connected: true, reconnected: !first})
		first = false
		backoff = o.min
		for ev := range ch {
			send(eventMsg{typ: ev.Type, data: ev.Data})
		}
		if ctx.Err() != nil {
			return
		}
		send(streamMsg{connected: false})
		if !wait() {
			return
		}
	}
}
