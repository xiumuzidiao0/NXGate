package config

import (
	"errors"
	"testing"
)

func TestNormalizeSubHost(t *testing.T) {
	validCases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"   ", ""},
		{"203.0.113.10", "203.0.113.10"},
		{"2001:db8::1", "2001:db8::1"},
		{"[2001:db8::1]", "2001:db8::1"},
		{"vpn.example.com", "vpn.example.com"},
		{"sub-1.gw.example.com.", "sub-1.gw.example.com"},
		{"nxgate", "nxgate"},
	}
	for _, tc := range validCases {
		got, err := NormalizeSubHost(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("NormalizeSubHost(%q) = (%q, %v), want (%q, nil)", tc.in, got, err, tc.want)
		}
	}

	invalidCases := []string{
		"https://vpn.example.com",
		"http://203.0.113.10:8787",
		"vpn.example.com:8443",
		"203.0.113.10/path",
		"user@vpn.example.com",
		"vpn.example.com?a=1",
		"vpn.example.com#frag",
		"vpn example.com",
		"vpn.example.com\nfoo",
		"-bad.example.com",
		"8787",
		"[not-an-ip]",
	}
	for _, in := range invalidCases {
		if got, err := NormalizeSubHost(in); !errors.Is(err, ErrInvalidSettings) {
			t.Errorf("NormalizeSubHost(%q) = (%q, %v), want ErrInvalidSettings", in, got, err)
		}
	}
}

func TestSubHostPersistenceAndClearSemantics(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	t.Setenv("SUB_HOST", "")

	cfg := LoadConfig()
	if cfg.GetSubHost() != "" {
		t.Fatalf("expected default empty sub_host (auto-detect), got %q", cfg.GetSubHost())
	}

	// Set custom sub_host via explicit presence.
	if err := cfg.UpdateSettingsWithPresence(SettingsDTO{SubHost: "vpn.example.com"}, map[string]bool{"sub_host": true}, nil); err != nil {
		t.Fatalf("set sub_host failed: %v", err)
	}
	if got := cfg.GetSubHost(); got != "vpn.example.com" {
		t.Fatalf("expected vpn.example.com, got %q", got)
	}

	// Partial update omitting sub_host must preserve it.
	if err := cfg.UpdateSettingsWithPresence(SettingsDTO{AgeEncryptEnabled: false}, map[string]bool{"age_encrypt_enabled": true}, nil); err != nil {
		t.Fatalf("partial update failed: %v", err)
	}
	if got := cfg.GetSubHost(); got != "vpn.example.com" {
		t.Fatalf("partial update should preserve sub_host, got %q", got)
	}

	// Explicit empty sub_host clears back to auto-detect and persists on reload.
	if err := cfg.UpdateSettingsWithPresence(SettingsDTO{SubHost: ""}, map[string]bool{"sub_host": true}, nil); err != nil {
		t.Fatalf("clear sub_host failed: %v", err)
	}
	if got := cfg.GetSubHost(); got != "" {
		t.Fatalf("expected cleared sub_host, got %q", got)
	}

	reloaded := LoadConfig()
	if got := reloaded.GetSubHost(); got != "" {
		t.Fatalf("expected reloaded sub_host empty, got %q", got)
	}

	// Invalid sub_host must be rejected.
	if err := cfg.UpdateSettingsWithPresence(SettingsDTO{SubHost: "https://bad.example.com:8443"}, map[string]bool{"sub_host": true}, nil); !errors.Is(err, ErrInvalidSettings) {
		t.Fatalf("expected ErrInvalidSettings for invalid sub_host, got %v", err)
	}
}
