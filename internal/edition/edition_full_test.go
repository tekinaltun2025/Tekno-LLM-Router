//go:build !nocli && !noui

package edition

import "testing"

func TestFullEdition(t *testing.T) {
	if Name != "desktop-cli" || !HasUI || !HasCLI {
		t.Fatalf("varsayılan derleme tam sürüm olmalı: %q ui=%v cli=%v", Name, HasUI, HasCLI)
	}
}
