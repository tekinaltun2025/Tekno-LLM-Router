package admin

import (
	"encoding/json"
	"strings"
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

func TestDiscoverHintExplainsCommonFailures(t *testing.T) {
	cases := map[string]string{
		"provider x address rejected: plain http is only allowed for explicitly local providers": "Özel ağa izin ver",
		"HTTP 401: nope": "API anahtarı",
		"HTTP 404: nf":   "elle ekleyin",
	}
	for in, want := range cases {
		if got := discoverHint(errString(in)); !strings.Contains(got, want) {
			t.Fatalf("%q -> %q, want to contain %q", in, got, want)
		}
	}
}

type errString string

func (e errString) Error() string { return string(e) }
