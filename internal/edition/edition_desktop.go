//go:build nocli && !noui

package edition

// Name: komut satırı/TUI kodu bağlanmaz.
const Name = Desktop

const (
	HasUI  = true
	HasCLI = false
)
