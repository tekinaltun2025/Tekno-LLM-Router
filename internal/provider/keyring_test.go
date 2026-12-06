package provider

import (
	"reflect"
	"testing"
)

func accountOf(args []string) string {
	for i, a := range args {
		if a == "-a" && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func TestMacKeychainArgsCarryProviderID(t *testing.T) {
	put := macKeychainPutArgs("openai", "sk-secret")
	get := macKeychainGetArgs("openai")
	del := macKeychainDeleteArgs("openai")
	for name, args := range map[string][]string{"put": put, "get": get, "delete": del} {
		if got := accountOf(args); got != "openai" {
			t.Errorf("%s: hesap = %q, beklenen openai (%v)", name, got, args)
		}
	}
	if !reflect.DeepEqual(put[len(put)-2:], []string{"-w", "sk-secret"}) {
		t.Errorf("put: sır sonda değil: %v", put)
	}
}

func TestMacKeychainArgsDifferPerProvider(t *testing.T) {
	if reflect.DeepEqual(macKeychainGetArgs("a"), macKeychainGetArgs("b")) {
		t.Error("farklı sağlayıcılar aynı anahtarlık sorgusunu üretti")
	}
	if reflect.DeepEqual(macKeychainDeleteArgs("a"), macKeychainDeleteArgs("b")) {
		t.Error("farklı sağlayıcılar aynı silme komutunu üretti")
	}
	if reflect.DeepEqual(macKeychainPutArgs("a", "x"), macKeychainPutArgs("b", "x")) {
		t.Error("farklı sağlayıcılar aynı kaydetme komutunu üretti")
	}
}
