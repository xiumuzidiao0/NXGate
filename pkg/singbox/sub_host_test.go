package singbox

import (
	"net"
	"testing"
)

func TestIsNonPublicIPAndHost(t *testing.T) {
	nonPublicIPs := []string{
		"127.0.0.1",
		"10.0.0.5",
		"172.17.0.1",
		"192.168.1.20",
		"100.64.0.1",
		"100.100.100.200",
		"169.254.1.2",
		"198.18.0.1",
		"0.0.0.0",
		"240.0.0.1",
		"::1",
		"::",
		"fc00::1",
		"fe80::1",
	}
	for _, s := range nonPublicIPs {
		if !IsNonPublicIP(net.ParseIP(s)) || !IsNonPublicHost(s) {
			t.Errorf("expected %q to be classified non-public", s)
		}
	}

	for _, s := range []string{"", "auto", "AUTO", "localhost", "foo.localhost"} {
		if !IsNonPublicHost(s) {
			t.Errorf("expected placeholder host %q to be non-public", s)
		}
	}

	publicHosts := []string{
		"1.1.1.1",
		"203.0.113.10",
		"198.51.100.42",
		"2001:db8::1",
		"[2001:db8::1]",
		"vpn.example.com",
	}
	for _, s := range publicHosts {
		if IsNonPublicHost(s) {
			t.Errorf("expected %q to be classified public", s)
		}
	}
}

func TestNativeManagerSetServerAddr(t *testing.T) {
	nm := NewNativeManager(t.TempDir(), "")
	nm.SetServerAddr("[2001:db8::1]")
	if got := nm.resolveShareAddr(); got != "2001:db8::1" {
		t.Fatalf("expected overridden addr 2001:db8::1, got %q", got)
	}
	nm.SetServerAddr("vpn.example.com")
	if got := nm.resolveShareAddr(); got != "vpn.example.com" {
		t.Fatalf("expected overridden addr vpn.example.com, got %q", got)
	}
	nm.SetServerAddr("")
	if nm.ServerAddr != "" || nm.cachedAddr != "" {
		t.Fatalf("expected cleared override and cache, got serverAddr=%q cached=%q", nm.ServerAddr, nm.cachedAddr)
	}
}
