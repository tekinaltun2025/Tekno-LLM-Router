package config

import (
	"testing"
)

func TestClassifyModel(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		{"Qwen 4 Max", TierBestName},
		{"Claude Opus 5.5", TierBestName},
		{"GPT-6.2 Astra", TierBestName},
		{"Claude Sonnet 5.5", TierBalancedName},
		{"Kimi K2.7 Code", TierBalancedName},
		{"DeepSeek V4.1 Flash", TierEconomyName},
		{"Claude Haiku 5.5", TierEconomyName},
		{"Muse Spark 1.3 Contributor", TierEconomyName},
		{"Gemini 3.5 Flash Lite", TierEconomyName},
		{"Qwen 3.7 Plus", TierBalancedName},
	}
	for _, c := range cases {
		got, _ := ClassifyModel(c.name)
		if got != c.want {
			t.Errorf("%s → %s, beklenen %s", c.name, got, c.want)
		}
	}
	if _, speed := ClassifyModel("DeepSeek V4 Flash"); speed != "fast" {
		t.Errorf("flash hızı %s", speed)
	}
}
