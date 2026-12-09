package guard

import (
	"net"
	"testing"
)

func TestIsBlockedIPExtra(t *testing.T) {
	for _, s := range []string{"198.18.0.1", "192.0.0.8", "64:ff9b::1", "2002::1", "169.254.170.2", "10.0.0.1"} {
		if !IsBlockedIP(net.ParseIP(s), false) {
			t.Fatalf("%s engellenmeliydi", s)
		}
	}
	if IsBlockedIP(net.ParseIP("100.64.0.5"), false) || IsBlockedIP(net.ParseIP("8.8.8.8"), false) {
		t.Fatal("100.64/10 ve genel adresler serbest olmalı")
	}
	if !IsBlockedIP(net.ParseIP("169.254.170.2"), true) {
		t.Fatal("metadata her zaman engelli")
	}
	if IsBlockedIP(net.ParseIP("198.18.0.1"), true) {
		t.Fatal("allowPrivate semantiği bozuldu")
	}
}
