//go:build nocli && !noui

package edition

import "testing"

func TestDesktopEdition(t *testing.T) {
	if Name != "desktop" || !HasUI || HasCLI {
		t.Fatalf("nocli: Masaüstü sürümü beklenir: %q ui=%v cli=%v", Name, HasUI, HasCLI)
	}
}
