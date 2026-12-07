package provider

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tekinaltun/llm-router/internal/config"
)

// Anthropic uyumlu uç sürüm başlığı ister, listeyi sayfalar ve görünen adı
// display_name ile verir; Gemini kimlikleri "models/" önekiyle gelir.
func TestDiscoverModelsAnthropicAndGoogleShapes(t *testing.T) {
	var gotVersion, gotLimit string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotVersion, gotLimit = r.Header.Get("anthropic-version"), r.URL.Query().Get("limit")
		if strings.HasPrefix(r.URL.Path, "/g/") {
			_, _ = w.Write([]byte(`{"data":[{"id":"models/gemini-x"}]}`))
			return
		}
		if gotVersion == "" {
			http.Error(w, "anthropic-version required", 400)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"claude-new","display_name":"Claude New"}]}`))
	}))
	defer srv.Close()
	t.Setenv("DISC_KEY", "k")
	cfg := &config.Config{Providers: []config.Provider{
		{ID: "a", Name: "A", Kind: "anthropic", BaseURL: srv.URL, OpenAIBaseURL: srv.URL + "/v1", AuthStyle: "x-api-key", EnvVar: "DISC_KEY", AllowPrivate: true, Enabled: true},
		{ID: "g", Name: "G", Kind: "google", BaseURL: srv.URL + "/g", AuthStyle: "bearer", EnvVar: "DISC_KEY", AllowPrivate: true, Enabled: true},
	}}
	r := New(func() *config.Config { return cfg }, nil, nil)
	ms, err := r.DiscoverModels(t.Context(), "a")
	if err != nil || len(ms) != 1 || ms[0].ID != "claude-new" || ms[0].Name != "Claude New" {
		t.Fatalf("anthropic discover: %v %+v", err, ms)
	}
	if gotVersion != "2023-06-01" || gotLimit != "1000" {
		t.Fatalf("version=%q limit=%q", gotVersion, gotLimit)
	}
	gs, err := r.DiscoverModels(t.Context(), "g")
	if err != nil || len(gs) != 1 || gs[0].ID != "gemini-x" {
		t.Fatalf("google discover: %v %+v", err, gs)
	}
}
