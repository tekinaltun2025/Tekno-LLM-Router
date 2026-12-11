package edition

import "testing"

func TestLabel(t *testing.T) {
	cases := []struct{ name, lang, want string }{
		{DesktopCLI, "tr", "Masaüstü + CLI"}, {DesktopCLI, "en", "Desktop + CLI"},
		{Desktop, "tr", "Masaüstü"}, {Desktop, "en", "Desktop"},
		{CLI, "tr", "CLI"}, {CLI, "en", "CLI"},
		{"yeni-bir-surum", "tr", "yeni-bir-surum"},
	}
	for _, c := range cases {
		if got := Label(c.name, c.lang); got != c.want {
			t.Errorf("Label(%q,%q)=%q, istenen %q", c.name, c.lang, got, c.want)
		}
	}
}

func TestThisEdition(t *testing.T) {
	if Name != DesktopCLI && Name != Desktop && Name != CLI {
		t.Fatalf("bilinmeyen sürüm adı %q", Name)
	}
	if ThisLabel("en") != Label(Name, "en") {
		t.Error("ThisLabel, Label(Name) ile aynı olmalı")
	}
}
