package envrules

import (
	"regexp"
	"strings"
	"testing"
)

var keyPattern = regexp.MustCompile(`^[\p{L}\p{N}_.\-\[\]]+$`)

func TestValidateKey(t *testing.T) {
	valid := []string{"A", "LOG_LEVEL", "spring.profile", "my-key", "list[0]", "1ABC", ".A", "-A", "ключ", "klíč"}
	for _, key := range valid {
		if err := ValidateKey(key); err != nil {
			t.Errorf("expected %q to be valid, got %v", key, err)
		}
	}

	invalid := []string{"", "A B", "A=B", "A:B", "A\nB", " A", "A ", "A$", "A#", "A\"", "A\xff", "A\x00"}
	for _, key := range invalid {
		if err := ValidateKey(key); err == nil {
			t.Errorf("expected %q to be invalid", key)
		}
	}
}

func TestIsValidKey_MatchesKeyPattern(t *testing.T) {
	cases := []string{
		"", "A", "LOG_LEVEL", "spring.profile", "my-key", "list[0]", "1ABC", ".A", "-A",
		"ключ", "klíč", "日本語_1", "key_with_✓", "key_with_\xff", "A B", "A=B", "A\tB", "a\u00a0b", "ключ-1[0].a", "ключ$1",
	}
	for _, key := range cases {
		got := IsValidKey(key)
		want := keyPattern.MatchString(key)
		if got != want {
			t.Errorf("IsValidKey(%q) = %v, keyPattern.MatchString = %v", key, got, want)
		}
	}
}

func FuzzIsValidKey(f *testing.F) {
	for _, seed := range []string{"", "LOG_LEVEL", "a.b-c[0]", "ключ", "A B", "A\xff"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, key string) {
		if got, want := IsValidKey(key), keyPattern.MatchString(key); got != want {
			t.Fatalf("IsValidKey(%q) = %v, want %v", key, got, want)
		}
	})
}

func TestValidateValue(t *testing.T) {
	valid := []string{"", "plain", "with space", "tab\there", "multi\nline\r\nvalue", "ünïcödé ✓", strings.Repeat("x", MaxValueBytes)}
	for _, value := range valid {
		if err := ValidateValue(value); err != nil {
			t.Errorf("expected %.20q to be valid, got %v", value, err)
		}
	}

	invalid := []string{strings.Repeat("x", MaxValueBytes+1), "bad\xff", "nul\x00", "bell\a", "escape\x1b", "del\x7f"}
	for _, value := range invalid {
		if err := ValidateValue(value); err == nil {
			t.Errorf("expected %.20q to be invalid", value)
		}
	}
}

func TestValidateValue_ErrorDoesNotContainValue(t *testing.T) {
	const secret = "do-not-leak-me"
	for _, value := range []string{secret + "\xff", secret + "\x00", secret + strings.Repeat("x", MaxValueBytes)} {
		err := ValidateValue(value)
		if err == nil {
			t.Fatalf("expected an error for %.30q", value)
		}
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("error contains the value: %v", err)
		}
	}
}
