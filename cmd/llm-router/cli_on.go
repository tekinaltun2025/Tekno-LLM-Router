//go:build !nocli

package main

import (
	"log"

	"github.com/tekinaltun/llm-router/internal/cli"
	"github.com/tekinaltun/llm-router/internal/state"
	"github.com/tekinaltun/llm-router/internal/tui"
)

// startLocalToken, yerel CLI için parolasız giriş jetonunu üretir; dönen işlev
// kapanışta jeton dosyasını siler.
func startLocalToken(app *state.App) (stop func()) {
	if err := app.InitLocalToken(); err != nil {
		log.Printf("cli token: %v (the CLI will ask for the admin password)", err)
	}
	return app.RemoveLocalToken
}

// usageCommandLine, `-h` çıktısındaki komut satırı.
const usageCommandLine = "       llm-router <command> ...      control a running router (see: llm-router help)\n"

// runCommand: komut verilmişse CLI'yi çalıştırır (handled=true, çıkış kodu code).
func runCommand(args []string) (code int, handled bool) {
	if !cli.HasCommand(args) {
		return 0, false
	}
	env := cli.OSEnv(Version)
	env.TUI = tui.Run // `llm-router tui`: tam ekran metin arayüzü
	return cli.Run(args, env), true
}
