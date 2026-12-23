package proxy

import (
	"testing"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
	"github.com/tekinaltun/llm-router/internal/state"
	"github.com/tekinaltun/llm-router/internal/store"
)

// Kredi bitince "ücretsiz" işaretli kardeş model beklemeye alınmaz; işaretli modelin
// hesap geneli tükenmesi de paralı modelleri bekletmez.
func TestExhaustionKeepsFreeMarkedSeparate(t *testing.T) {
	paid := core.Model{ID: "cr/paid", ProviderID: "cr", UpstreamID: "paid", Enabled: true,
		Price: core.Price{InputPerMTok: 1, OutputPerMTok: 1}}
	free := paid
	free.ID, free.UpstreamID, free.Free = "cr/free", "free-one", true
	cfg := config.Default()
	cfg.Providers = []config.Provider{{ID: "cr", BaseURL: "https://cr.example.com/v1", Billing: "credit", Enabled: true}}
	cfg.Models = []core.Model{paid, free}
	for _, tc := range []struct{ failed, parked, open core.Model }{
		{paid, paid, free},
		{free, free, paid},
	} {
		st, err := store.Open(t.TempDir() + "/r.db")
		if err != nil {
			t.Fatal(err)
		}
		p := New(&state.App{Store: st, Bus: state.NewBus()})
		p.markExhausted(cfg, tc.failed, exhaustion{account: true, kind: "balance"}, "bakiye bitti")
		if _, until, _, _ := st.Health(tc.parked.ID); until.IsZero() {
			t.Errorf("%s beklemeye alınmalıydı", tc.parked.ID)
		}
		if _, until, _, _ := st.Health(tc.open.ID); !until.IsZero() {
			t.Errorf("%s bekletilmemeli (%s tükendi)", tc.open.ID, tc.failed.ID)
		}
		st.Close()
	}
}
