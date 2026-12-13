package api

import (
	"net/url"
	"strings"
	"testing"
)

func TestNormalizeInstanceURL(t *testing.T) {
	cases := map[string]string{
		"https://ops.example.com":               "https://ops.example.com",
		" https://ops.example.com/ ":            "https://ops.example.com",
		"https://10.0.0.5:8443/":                "https://10.0.0.5:8443",
		"https://u:p@ops.example.com/ip/?x=1#y": "https://ops.example.com/ip",
	}
	for in, want := range cases {
		got, err := normalizeInstanceURL(in)
		if err != nil || got != want {
			t.Errorf("normalizeInstanceURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "ops.example.com", "ftp://ops.example.com", "javascript:alert(1)", "https://", "http://10.0.0.5:8080", "http://ops.example.com"} {
		if _, err := normalizeInstanceURL(bad); err == nil {
			t.Errorf("normalizeInstanceURL(%q) accepted a bad URL", bad)
		}
	}
}

func TestBuildMobilePairingURI(t *testing.T) {
	uri := buildMobilePairingURI("https://ops.example.com:8443/ip", "abc_-123")
	if !strings.HasPrefix(uri, "infrapilot://pair?") {
		t.Fatalf("unexpected scheme: %s", uri)
	}
	u, err := url.Parse(uri)
	if err != nil {
		t.Fatal(err)
	}
	if got := u.Query().Get("url"); got != "https://ops.example.com:8443/ip" {
		t.Errorf("url = %q", got)
	}
	if got := u.Query().Get("code"); got != "abc_-123" {
		t.Errorf("code = %q", got)
	}
}

func TestGeneratePairingCodeIsRandom(t *testing.T) {
	a, err := generatePairingCode()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := generatePairingCode()
	if a == b || len(a) != 43 {
		t.Errorf("weak pairing codes: %q %q", a, b)
	}
}

func TestSanitizeDeviceName(t *testing.T) {
	if got := sanitizeDeviceName("  "); got != "Mobile device" {
		t.Errorf("empty name = %q", got)
	}
	if got := sanitizeDeviceName(" Pixel\n 9   Pro "); got != "Pixel 9 Pro" {
		t.Errorf("whitespace name = %q", got)
	}
	if got := sanitizeDeviceName(strings.Repeat("é", 100)); len([]rune(got)) != mobileDeviceNameMax {
		t.Errorf("long name has %d runes", len([]rune(got)))
	}
}
