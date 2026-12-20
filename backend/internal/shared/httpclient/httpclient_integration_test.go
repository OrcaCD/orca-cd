//go:build integration

package httpclient

import (
	"strings"
	"testing"
)

func TestGet_BlocksNipIODNSRebinding(t *testing.T) {
	resp, err := Get(t.Context(), "http://www.192.168.0.1.nip.io/")
	if err == nil {
		if closeErr := resp.Body.Close(); closeErr != nil {
			t.Errorf("failed to close response body: %v", closeErr)
		}
		t.Fatal("expected SSRF error for nip.io hostname resolving to private IP, got nil")
	}
	if !strings.Contains(err.Error(), "SSRF") {
		t.Skipf("local DNS resolver blocked nip.io before SSRF check could run: %v", err)
	}
}

func assertSSRFBlocked(t *testing.T, url string) {
	t.Helper()

	resp, err := Get(t.Context(), url)
	if err == nil {
		if closeErr := resp.Body.Close(); closeErr != nil {
			t.Errorf("failed to close response body: %v", closeErr)
		}
		t.Fatalf("expected SSRF error for %s, got nil", url)
	}
	if !strings.Contains(err.Error(), "SSRF") {
		t.Errorf("expected SSRF error for %s, got: %v", url, err)
	}
}

func TestGet_BlocksSSRFViaRedirect(t *testing.T) {
	tests := []struct {
		name string
		path string
	}{
		{"ipv4", "/ssrf-test"},
		{"ipv4 redirect chain", "/ssrf-test-twice"},
		{"ipv6", "/ssrf-test-ipv6"},
		{"ipv6 redirect chain", "/ssrf-test-ipv6-twice"},
		{"protocol-relative", "/ssrf-test-protocol-relative"},
		{"protocol-relative redirect chain", "/ssrf-test-protocol-relative-twice"},
		{"non-ascii user input", "/ssrf-test-4"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertSSRFBlocked(t, "http://ssrf-redirects.testssandbox.com"+tt.path)
		})
	}
}

func TestGet_BlocksSSRFViaRedirectOnHostVariants(t *testing.T) {
	tests := []struct {
		name string
		url  string
	}{
		{"https", "https://ssrf-redirects.testssandbox.com/ssrf-test"},
		{"unicode host", "https://ssrf-rédirects.testssandbox.com/ssrf-test"},
		{"punycode host", "https://xn--ssrf-rdirects-ghb.testssandbox.com/ssrf-test"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertSSRFBlocked(t, tt.url)
		})
	}
}
