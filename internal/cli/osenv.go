package cli

import (
	"os"
	"strconv"

	"golang.org/x/term"
)

// OSEnv, gerçek süreç için Env kurar: standart akışlar, ortam değişkenleri ve
// terminal algılama (parola istemi için ekosuz okuma dahil).
func OSEnv(version string) Env {
	stdinFD, stdoutFD := int(os.Stdin.Fd()), int(os.Stdout.Fd())
	env := Env{
		Stdin:            os.Stdin,
		Stdout:           os.Stdout,
		Stderr:           os.Stderr,
		Getenv:           os.Getenv,
		StdinIsTerminal:  term.IsTerminal(stdinFD),
		StdoutIsTerminal: term.IsTerminal(stdoutFD),
		Version:          version,
	}
	if env.StdoutIsTerminal {
		if w, _, err := term.GetSize(stdoutFD); err == nil {
			env.Width = w
		}
	}
	if env.Width == 0 {
		if w, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil {
			env.Width = w
		}
	}
	env.ReadPassword = func() (string, error) {
		b, err := term.ReadPassword(stdinFD)
		return string(b), err
	}
	return env
}
