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

func TestGet_BlocksSSRFViaRedirect(t *testing.T) {
	resp, err := Get(t.Context(), "http://ssrf-redirects.testssandbox.com/ssrf-test")
	if err == nil {
		if closeErr := resp.Body.Close(); closeErr != nil {
			t.Errorf("failed to close response body: %v", closeErr)
		}
		t.Fatal("expected SSRF error for redirect to 127.0.0.1, got nil")
	}
	if !strings.Contains(err.Error(), "SSRF") {
		t.Errorf("expected SSRF error, got: %v", err)
	}
}

func TestGet_BlocksSSRFViaIPv6RedirectChain(t *testing.T) {
	resp, err := Get(t.Context(), "http://ssrf-redirects.testssandbox.com/ssrf-test-ipv6-twice")
	if err == nil {
		if closeErr := resp.Body.Close(); closeErr != nil {
			t.Errorf("failed to close response body: %v", closeErr)
		}
		t.Fatal("expected SSRF error for redirect chain ending at [::1], got nil")
	}
	if !strings.Contains(err.Error(), "SSRF") {
		t.Errorf("expected SSRF error, got: %v", err)
	}
}
