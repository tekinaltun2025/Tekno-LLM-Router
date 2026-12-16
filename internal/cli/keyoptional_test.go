package cli

import "testing"

// Yalnız LM Studio kartı, anahtarsız olsa da isteğe bağlı anahtar kabul eder.
func TestProviderViewKeyOptional(t *testing.T) {
	mk := func(kind, auth string) ProviderView {
		return ProviderView{Provider: map[string]any{"kind": kind, "auth_style": auth}}
	}
	cases := []struct {
		kind, auth string
		want       bool
	}{
		{"lmstudio", "none", true},
		{"claudecode", "none", false},
		{"custom", "bearer", false},
		{"lmstudio", "bearer", false},
	}
	for _, c := range cases {
		if got := mk(c.kind, c.auth).KeyOptional(); got != c.want {
			t.Errorf("%s/%s: KeyOptional = %v, istenen %v", c.kind, c.auth, got, c.want)
		}
	}
}
