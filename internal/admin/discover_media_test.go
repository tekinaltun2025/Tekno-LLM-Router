package admin

import (
	"context"
	"net/http"
	"testing"

	"github.com/tekinaltun/llm-router/internal/core"
)

// Keşfedilen modeller yalnız text/tools alıyordu; görselli istek yerel görsel
// modelleri "yetenek uyumsuz" diye eliyordu. Ad tahmini artık vision ekler.
func TestDiscoveredModelsGetInferredMediaCaps(t *testing.T) {
	app, srv := testApp(t)
	up := jsonServer(t, func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, 200, map[string]any{"data": []any{
			map[string]any{"id": "qwen2.5-vl-7b-instruct"},
			map[string]any{"id": "qwen2.5-omni-7b"},
			map[string]any{"id": "qwen3-coder-30b"},
		}})
	})
	pointCustomTestAt(t, app, up.URL+"/v1")
	p, _ := app.Config().Provider("custom-test")
	if _, err := srv.discoverModels(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	caps := map[string][]string{}
	for _, m := range app.Config().Models {
		caps[m.UpstreamID] = m.Capabilities
	}
	has := func(id, c string) bool {
		for _, x := range caps[id] {
			if x == c {
				return true
			}
		}
		return false
	}
	if !has("qwen2.5-vl-7b-instruct", core.CapVision) || has("qwen2.5-vl-7b-instruct", core.CapAudio) {
		t.Errorf("vl modeli: %v", caps["qwen2.5-vl-7b-instruct"])
	}
	if !has("qwen2.5-omni-7b", core.CapAudio) || !has("qwen2.5-omni-7b", core.CapVideo) || !has("qwen2.5-omni-7b", core.CapVision) {
		t.Errorf("omni modeli: %v", caps["qwen2.5-omni-7b"])
	}
	if c := caps["qwen3-coder-30b"]; has("qwen3-coder-30b", core.CapVision) || has("qwen3-coder-30b", core.CapAudio) || !has("qwen3-coder-30b", core.CapTools) {
		t.Errorf("coder modeli yalnız metin+araç almalı: %v", c)
	}
}
