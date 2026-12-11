//go:build nocli

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tekinaltun/llm-router/internal/edition"
)

// nocli: sürüm adı ve sabitler.
func TestNoCLIEdition(t *testing.T) {
	if edition.Name != "desktop" || !edition.HasUI || edition.HasCLI {
		t.Fatalf("nocli = Masaüstü sürümü: %q ui=%v cli=%v", edition.Name, edition.HasUI, edition.HasCLI)
	}
}

// nocli: cli.token üretilmez; local_token girişi her zaman reddedilir.
func TestNoLocalTokenWithoutCLI(t *testing.T) {
	app := testApp(t)
	stop := startLocalToken(app)
	defer stop()
	if _, err := os.Stat(filepath.Join(app.DataDir, "cli.token")); !os.IsNotExist(err) {
		t.Fatalf("nocli sürümünde cli.token olmamalı (err=%v)", err)
	}
	if app.CheckLocalToken("herhangi-bir-jeton") {
		t.Error("başlatılmamış yerel jeton hiçbir değeri kabul etmemeli")
	}
}

// nocli: komut verilirse tek satır açıklama + çıkış 2; bayraklar komut sayılmaz.
func TestNoCLICommandRefused(t *testing.T) {
	for _, a := range [][]string{{"status"}, {"tui"}, {"--lang", "tr", "keys", "list"}, {"-config", "x.json", "help"}, {"--", "status"}} {
		if !hasCommand(a) {
			t.Errorf("hasCommand(%v) = false", a)
		}
		if code, handled := runCommand(a); !handled || code != 2 {
			t.Errorf("runCommand(%v) = %d,%v; 2,true beklenir", a, code, handled)
		}
	}
	for _, a := range [][]string{nil, {"-reset-admin"}, {"--version"}, {"-config", "x.json"}, {"-data=/tmp/x", "--reset-admin"}} {
		if hasCommand(a) {
			t.Errorf("hasCommand(%v) = true", a)
		}
		if _, handled := runCommand(a); handled {
			t.Errorf("runCommand(%v) komutu yutmamalı", a)
		}
	}
}

func TestNoCLIMessageLanguage(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if m := noCLIMessage(env(map[string]string{"LANG": "tr_TR.UTF-8"})); m == "" || m[:2] != "Bu" {
		t.Errorf("tr ileti: %q", m)
	}
	if m := noCLIMessage(env(nil)); m[:4] != "This" {
		t.Errorf("en ileti: %q", m)
	}
}
