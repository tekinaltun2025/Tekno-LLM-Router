package router

import (
	"testing"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
)

// Model "ücretsiz" işareti sağlayıcının ücret türünden önce gelir; yerel sağlayıcıda etkisizdir.
func TestCostClassFreeMark(t *testing.T) {
	m := core.Model{ID: "x/m", UpstreamID: "glm-4.7-flash"}
	for _, tc := range []struct {
		name        string
		prov        config.Provider
		plain, mark string
	}{
		{"kredi", config.Provider{BaseURL: "https://a.example.com/v1", Billing: "credit"}, ClassCredit, ClassFree},
		{"abonelik", config.Provider{BaseURL: "https://a.example.com/v1", Billing: "subscription"}, ClassSubscription, ClassFree},
		{"yerel", config.Provider{BaseURL: "http://127.0.0.1:1/v1", Billing: "credit"}, ClassLocal, ClassLocal},
	} {
		free := m
		free.Free = true
		if got := CostClass(m, tc.prov); got != tc.plain {
			t.Errorf("%s işaretsiz: %s, beklenen %s", tc.name, got, tc.plain)
		}
		if got := CostClass(free, tc.prov); got != tc.mark {
			t.Errorf("%s işaretli: %s, beklenen %s", tc.name, got, tc.mark)
		}
	}
}

// Dengeli kipte işaretli kredi modeli aboneliğin ve yerelin önüne geçer; kardeşi sonda kalır.
func TestBalancedFreeMarkedModelFirst(t *testing.T) {
	e, cfg, _ := balancedEngine(t, bal("cr1/a", "local/a", "sub1/b", "cr1/b"))
	for i := range cfg.Models {
		if cfg.Models[i].ID == "cr1/b" {
			cfg.Models[i].Free = true
		}
	}
	wantIDs(t, decide(t, e, Input{Parsed: customRouteRequest("b")}), "cr1/b", "sub1/b", "local/a", "cr1/a")
}
