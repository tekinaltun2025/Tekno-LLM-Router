//go:build noui && !nocli

package edition

import "testing"

func TestCLIEdition(t *testing.T) {
	if Name != "cli" || HasUI || !HasCLI {
		t.Fatalf("noui: CLI sürümü beklenir: %q ui=%v cli=%v", Name, HasUI, HasCLI)
	}
}
