package admin

import (
	"encoding/json"
	"testing"
)

func TestFlattenSkipsSecretsAndNests(t *testing.T) {
	var raw any
	_ = json.Unmarshal([]byte(`{"credits":{"planId":"pro","monthlyCredits":42.5,"windowLimits":{"fiveHour":3,"weekly":7}},"access_token":"X","nested":{"apiKey":"Y","ok":true}}`), &raw)
	var out []extField
	flatten("", raw, 0, &out)
	got := map[string]string{}
	for _, f := range out {
		got[f.Key] = f.Value
	}
	for k, want := range map[string]string{"credits.planId": "pro", "credits.monthlyCredits": "42.5", "credits.windowLimits.fiveHour": "3", "nested.ok": "true"} {
		if got[k] != want {
			t.Fatalf("%s = %q, want %q (all: %v)", k, got[k], want, got)
		}
	}
	if _, bad := got["access_token"]; bad {
		t.Fatal("secret-like key was not skipped")
	}
	if _, bad := got["nested.apiKey"]; bad {
		t.Fatal("secret-like nested key was not skipped")
	}
}
