package provider

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/tekinaltun/llm-router/internal/config"
)

// LM Studio kartı anahtarsızdır, ama ağdaki Magnitude başka cihazlardan Bearer
// anahtarı ister: kullanıcı anahtar kaydettiyse model keşfi ve bağlantı sınaması
// onu göndermeli. Kaydetmediyse ya da başka bir "none" sağlayıcıysa göndermemeli.
func TestLMStudioOptionalBearerKey(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		if gotAuth != "Bearer magnitude-key" {
			http.Error(w, `{"error":{"message":"A Magnitude API key is required from other devices."}}`, 401)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"qwen-local"}]}`))
	}))
	defer srv.Close()

	lms := config.Provider{ID: "lmstudio", Name: "LM Studio", Kind: "lmstudio", BaseURL: srv.URL + "/v1",
		AuthStyle: "none", EnvVar: "LMS_OPT_KEY", AllowPrivate: true, Enabled: true}
	bridge := config.Provider{ID: "claudecode", Name: "Claude Code", Kind: "claudecode", BaseURL: srv.URL + "/v1",
		AuthStyle: "none", EnvVar: "LMS_OPT_KEY", AllowPrivate: true, Enabled: true}
	cfg := &config.Config{Providers: []config.Provider{lms, bridge}}
	r := New(func() *config.Config { return cfg }, nil, nil)

	// Anahtar kayıtlı: keşif ve bağlantı sınaması Bearer gönderir.
	t.Setenv("LMS_OPT_KEY", "magnitude-key")
	ms, err := r.DiscoverModels(t.Context(), "lmstudio")
	if err != nil || len(ms) != 1 || ms[0].ID != "qwen-local" {
		t.Fatalf("anahtarlı keşif: %v %+v", err, ms)
	}
	if gotAuth != "Bearer magnitude-key" {
		t.Fatalf("Authorization = %q", gotAuth)
	}
	gotAuth = ""
	if _, err := r.TestConnectionWith(t.Context(), lms); err != nil {
		t.Fatalf("bağlantı sınaması: %v", err)
	}
	if gotAuth != "Bearer magnitude-key" {
		t.Fatalf("sınamada Authorization = %q", gotAuth)
	}

	// Yerel Claude Code köprüsü gibi diğer "none" sağlayıcılara anahtar gitmez.
	gotAuth = "-"
	if _, err := r.DiscoverModels(t.Context(), "claudecode"); err == nil {
		t.Fatal("claudecode anahtar göndermemeli (sunucu 401 verir)")
	}
	if gotAuth != "" {
		t.Fatalf("claudecode Authorization göndermemeliydi, gitti: %q", gotAuth)
	}
}
