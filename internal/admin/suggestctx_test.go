package admin

import (
	"testing"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
)

// Yönlendirme önerisi de bağlamı bilinmeyen (0) modeli elemez.
func TestSuggestMinContextKeepsUnknown(t *testing.T) {
	sp := promptSpec{MinContext: 100000}
	if !sp.match(core.Model{ID: "p/a", ContextWindow: 0}, config.Provider{ID: "p"}) {
		t.Error("bağlamı bilinmeyen model elenmemeli")
	}
	if sp.match(core.Model{ID: "p/b", ContextWindow: 32768}, config.Provider{ID: "p"}) {
		t.Error("küçük bağlamlı model elenmeli")
	}
}
