package admin

import (
	"testing"

	"github.com/tekinaltun/llm-router/internal/core"
)

func TestCommandCodePriceExtraction(t *testing.T) {
	body := []byte(`... {\"id\":\"kimi-k2.7-code\",\"name\":\"Kimi K2.7 Code\",\"category\":\"opensource\",\"provider\":\"Moonshot AI\",\"inputCost\":0.95,\"outputCost\":4,\"cacheReadCost\":0.19,\"planBudgetUsd\":{}} ... {\"id\":\"deepseek-v4.1-flash\",\"name\":\"DeepSeek V4.1 Flash (latest)\",\"category\":\"opensource\",\"provider\":\"DeepSeek\",\"inputCost\":0.15,\"outputCost\":0.6,\"cacheReadCost\":0.003,\"cacheWriteCost\":0.01} ...`)
	prices, err := func() ([]namedPrice, error) {
		matches := ccPriceRe.FindAllSubmatch(body, -1)
		out := make([]namedPrice, 0, len(matches))
		for _, m := range matches {
			out = append(out, namedPrice{ID: string(m[1]), Name: string(m[2])})
		}
		return out, nil
	}()
	if err != nil || len(prices) != 2 {
		t.Fatalf("fiyat sayısı %d, hata %v", len(prices), err)
	}
	m := core.Model{DisplayName: "Kimi K2.7 Code", UpstreamID: "moonshotai/Kimi-K2.7-Code"}
	if _, ok := matchNamedPrice(prices, m); !ok {
		t.Fatal("Command Code fiyatı eşleşmedi")
	}
	deep := core.Model{DisplayName: "DeepSeek V4.1 Flash", UpstreamID: "deepseek/deepseek-v4.1-flash"}
	if _, ok := matchNamedPrice(prices, deep); !ok {
		t.Fatal("DeepSeek fiyatı eşleşmedi")
	}
}
