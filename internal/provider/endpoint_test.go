package provider

import "testing"

// Sürüm numaralı adresler (Z.AI /v4, Volcengine /v3, ...) kendi sürümünü taşır;
// router bunlara ikinci bir /v1 eklememeli.
func TestEndpointVersionedBase(t *testing.T) {
	cases := []struct {
		base, path, want string
	}{
		// Eski davranış korunur.
		{"https://api.openai.com/v1", "chat", "https://api.openai.com/v1/chat/completions"},
		{"https://api.openai.com/v1", "models", "https://api.openai.com/v1/models"},
		{"https://api.example.com", "chat", "https://api.example.com/v1/chat/completions"},
		{"https://api.example.com", "models", "https://api.example.com/v1/models"},
		{"https://gen.example.com/v1beta", "chat", "https://gen.example.com/v1beta/chat/completions"},
		{"https://x.example.com/v1/chat/completions", "chat", "https://x.example.com/v1/chat/completions"},
		// Z.AI, Volcengine ve benzerleri: sürüm zaten adreste.
		{"https://api.z.ai/api/paas/v4", "chat", "https://api.z.ai/api/paas/v4/chat/completions"},
		{"https://api.z.ai/api/paas/v4", "models", "https://api.z.ai/api/paas/v4/models"},
		{"https://api.z.ai/api/coding/paas/v4", "chat", "https://api.z.ai/api/coding/paas/v4/chat/completions"},
		{"https://ark.cn-beijing.volces.com/api/v3", "chat", "https://ark.cn-beijing.volces.com/api/v3/chat/completions"},
		{"https://host.example.com/v2", "models", "https://host.example.com/v2/models"},
		// Sürüm benzeri ama sürüm olmayan son parçalar etkilenmez.
		{"https://host.example.com/vendor", "chat", "https://host.example.com/vendor/v1/chat/completions"},
		{"https://host.example.com/v", "chat", "https://host.example.com/v/v1/chat/completions"},
		{"https://host.example.com/v4x", "chat", "https://host.example.com/v4x/v1/chat/completions"},
	}
	for _, c := range cases {
		if got := (Target{BaseURL: c.base}).Endpoint(c.path); got != c.want {
			t.Errorf("Endpoint(%q, %q) = %q; istenen %q", c.base, c.path, got, c.want)
		}
	}
}
