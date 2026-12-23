package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tekinaltun/llm-router/internal/cli"
)

func TestRouteModesContainBalanced(t *testing.T) {
	if !slices.Contains(routeModes, "balanced") {
		t.Fatal(routeModes)
	}
}

// 80×24'te yeni ekran durumları (dengeli mod, başvurular + taslak, bekleyen model ve
// çok satırlı ham hata) çerçeveyi bozmaz.
func TestQuotaStatesFitNarrowScreen(t *testing.T) {
	api := richAPI()
	long := "p1/" + strings.Repeat("çok-uzun-model-", 6)
	api.models = append(api.models, mdl(long, "p1", "Uzun", "dengeli", true))
	routes := api.routing.Routing["routes"].([]any)
	first := cli.Map(routes[0])
	first["mode"] = "balanced"
	api.routing.Routing["explicit_fallback_route"] = first["name"]
	api.routing.Routing["background_route"] = first["name"]
	api.ov.Health = []cli.HealthRow{{ModelID: long, DisabledUntil: time.Now().Add(time.Hour),
		LastError: "upstream 500:\n{\n\t\"error\": \"" + strings.Repeat("x", 200) + "\"\n}"}}

	hh := loaded(t, api, 80, 24)
	hh.goTab(tabProviders)
	hh.mustContain("Beklemede")
	checkFrame(t, "providers", hh.m, 80, 24)
	hh.press("enter")
	checkFrame(t, "provider models", hh.m, 80, 24)
	hh.goTab(tabRouting)
	checkFrame(t, "routing", hh.m, 80, 24)
	hh.press("o") // kirli taslak: bildirim ve başvurular aynı satırda
	checkFrame(t, "routing dirty", hh.m, 80, 24)
}
