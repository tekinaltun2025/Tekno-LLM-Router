//go:build nocli

package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/tekinaltun/llm-router/internal/state"
)

// startLocalToken: bu sürümde CLI yok, cli.token üretilmez (local_token girişi
// her zaman reddedilir).
func startLocalToken(*state.App) (stop func()) { return func() {} }

// usageCommandLine: bu sürümde komut satırı yok.
const usageCommandLine = ""

// valueFlags, değer alan genel bayraklardır (CLI'deki tabloyla aynı adlar).
var valueFlags = map[string]bool{"config": true, "data": true, "data-dir": true, "url": true, "lang": true}

// hasCommand, bayrak olmayan ilk argüman (komut adı) var mı bakar. CLI paketi
// bu sürümde bağlanmadığından aynı kural burada küçük bir kopyadır.
func hasCommand(args []string) bool {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			return i+1 < len(args)
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			name := strings.TrimLeft(a, "-")
			if !strings.Contains(name, "=") && valueFlags[name] {
				i++
			}
			continue
		}
		return true
	}
	return false
}

// runCommand: bu sürümde komut satırı yok; komut verilirse tek satır açıklama
// yazıp 2 ile çıkar.
func runCommand(args []string) (code int, handled bool) {
	if !hasCommand(args) {
		return 0, false
	}
	fmt.Fprintln(os.Stderr, noCLIMessage(os.Getenv))
	return 2, true
}

// noCLIMessage, ortam diline göre tek satırlık açıklamadır.
func noCLIMessage(getenv func(string) string) string {
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := getenv(k); v != "" {
			if strings.HasPrefix(strings.ToLower(v), "tr") {
				return "Bu pakette komut satırı arayüzü yok (Masaüstü sürümü): yönetim için tarayıcıda yönetim adresini kullanın (varsayılan http://127.0.0.1:8788) ya da CLI veya Masaüstü + CLI paketini indirin."
			}
			break
		}
	}
	return "This package has no command-line interface (Desktop edition): use the browser at the admin address (default http://127.0.0.1:8788), or download the CLI or the Desktop + CLI package."
}
