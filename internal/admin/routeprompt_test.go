package admin

import (
	"reflect"
	"testing"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
)

func TestParseIDArrayToleratesChatter(t *testing.T) {
	got := parseIDArray("Elbette:\n```json\n[\"a/b\", \"c\"]\n```")
	if !reflect.DeepEqual(got, []string{"a/b", "c"}) {
		t.Fatalf("got %v", got)
	}
	if parseIDArray("uygun yok") != nil || parseIDArray("[bozuk") != nil {
		t.Fatal("geçersiz yanıt dizi vermemeli")
	}
}

func TestPromptSpecFiltersPaidAndSortsCheapest(t *testing.T) {
	mk := func(id, prov string, in, out float64) core.Model {
		return core.Model{ID: id, ProviderID: prov, DisplayName: id, Price: core.Price{InputPerMTok: in, OutputPerMTok: out}, Enabled: true}
	}
	ms := []core.Model{mk("a", "x", 5, 15), mk("b", "x", 0, 0), mk("c", "claudecode", 0, 0), mk("d", "x", 1, 3), mk("e", "x", 2, 2)}
	sp := promptSpec{IncludeKinds: []string{"paid"}, Sort: "cheapest", Limit: 2}
	var out []core.Model
	for _, m := range ms {
		if sp.match(m, config.Provider{ID: m.ProviderID}) {
			out = append(out, m)
		}
	}
	sortModels(out, sp.Sort)
	if len(out) != 3 || out[0].ID != "d" || out[1].ID != "e" {
		t.Fatalf("beklenen d,e,a; gelen %v", out)
	}
}
