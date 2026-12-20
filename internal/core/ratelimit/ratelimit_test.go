package ratelimit

import (
	"net/netip"
	"strings"
	"testing"
)

func TestParseTrustedProxiesIsExplicitAndStrict(t *testing.T) {
	proxies, err := ParseTrustedProxies("127.0.0.1/32, 10.0.0.0/8,::1")
	if err != nil {
		t.Fatalf("ParseTrustedProxies: %v", err)
	}
	if len(proxies) != 3 {
		t.Fatalf("prefixes = %v", proxies)
	}
	for _, test := range []struct {
		addr string
		want bool
	}{
		{"127.0.0.1", true},
		{"10.20.30.40", true},
		{"::1", true},
		{"127.0.0.2", false},
		{"2001:db8::1", false},
	} {
		addr := netip.MustParseAddr(test.addr)
		found := false
		for _, prefix := range proxies {
			if prefix.Contains(addr) {
				found = true
				break
			}
		}
		if found != test.want {
			t.Errorf("trusted(%s) = %t, want %t", test.addr, found, test.want)
		}
	}
	if proxies, err := ParseTrustedProxies("   "); err != nil || len(proxies) != 0 {
		t.Fatalf("empty trusted proxies = %v, %v", proxies, err)
	}
	for _, raw := range []string{"not-an-ip", "127.0.0.1,", "proxy.example.test", "127.0.0.1/33", "fe80::1%eth0"} {
		if _, err := ParseTrustedProxies(raw); err == nil {
			t.Errorf("ParseTrustedProxies(%q) was accepted", raw)
		}
	}
}

func TestClassesAreFixedAndDefaultsComplete(t *testing.T) {
	classes := Classes()
	defaults := Defaults()
	if len(classes) != len(defaults) {
		t.Fatalf("classes = %v, defaults = %v", classes, defaults)
	}
	for _, class := range classes {
		if !ValidClass(class) {
			t.Errorf("unknown class %q", class)
		}
		limit := defaults[class]
		if limit.Requests <= 0 || limit.Window <= 0 {
			t.Errorf("default for %q = %+v", class, limit)
		}
	}
	if _, err := ParseOverrides(`{"unknown":{"requests":1,"window_seconds":60}}`); err == nil ||
		!strings.Contains(err.Error(), "unknown class") {
		t.Fatalf("unknown class error = %v", err)
	}
}
