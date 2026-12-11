package e2e

import (
	"net/http"
	"strings"
	"testing"

	"github.com/tekinaltun/llm-router/internal/edition"
)

// `status` sunucunun paketini bir satırda gösterir.
func TestCLIStatusShowsEdition(t *testing.T) {
	f := newCLIFix(t, true)
	out := f.ok("status")
	want := edition.Label(edition.Name, "en")
	if !strings.Contains(out, "Edition") || !strings.Contains(out, want) {
		t.Fatalf("status çıktısında paket satırı yok (%q beklenir):\n%s", want, out)
	}
}

// Eski bir sunucu /me'de "edition" göndermez: satır hiç yazılmaz.
func TestCLIStatusOldServerOmitsEdition(t *testing.T) {
	f := newCLIFix(t, true)
	f.mu.Lock()
	f.hook = func(w http.ResponseWriter, r *http.Request, body []byte) bool {
		if r.Method == "GET" && r.URL.Path == "/admin/api/me" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"authenticated":true,"csrf":"x","version":"3.0.2","language":"en"}`))
			return true
		}
		return false
	}
	f.mu.Unlock()
	out := f.ok("status")
	if strings.Contains(out, "Edition") {
		t.Fatalf("eski sunucuda paket satırı olmamalı:\n%s", out)
	}
}

// `help` başlığı bu ikilinin paketini söyler (ağa dokunmaz); --version çıktısı değişmez.
func TestCLIHelpHeaderShowsEdition(t *testing.T) {
	f := newCLIFix(t, true)
	out := f.ok("help")
	first := strings.SplitN(out, "\n", 2)[0]
	if !strings.Contains(first, "edition: "+edition.Label(edition.Name, "en")) {
		t.Fatalf("help başlığı: %q", first)
	}
	if v := strings.TrimSpace(f.ok("version")); v != "test" {
		t.Fatalf("version çıktısı yalın sürüm olmalı: %q", v)
	}
}
