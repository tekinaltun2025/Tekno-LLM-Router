//go:build noui && !nocli

package edition

// Name: tarayıcı arayüzü (ui/) gömülmez.
const Name = CLI

const (
	HasUI  = false
	HasCLI = true
)
