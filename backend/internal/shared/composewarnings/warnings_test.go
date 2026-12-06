package composewarnings

import (
	"reflect"
	"testing"
)

func TestHash(t *testing.T) {
	if got, want := Hash("abc"), "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"; got != want {
		t.Errorf("Hash(%q) = %q, want %q", "abc", got, want)
	}
}

func TestIsKnownCode(t *testing.T) {
	for _, code := range []string{
		CodeInvalidCompose,
		CodeUnsupportedComposeFeature,
		CodeMissingRestartPolicy,
		CodeDatabaseWithoutVolume,
		CodePrivilegedContainer,
		CodeHostNetwork,
		CodeHostNamespace,
	} {
		if !IsKnownCode(code) {
			t.Errorf("IsKnownCode(%q) = false, want true", code)
		}
	}

	for _, code := range []string{"", "floating_image_reference", "unknown_code"} {
		if IsKnownCode(code) {
			t.Errorf("IsKnownCode(%q) = true, want false", code)
		}
	}
}

func TestDecodeFiltersUnknownWarnings(t *testing.T) {
	got, err := Decode(`[{"code":"floating_image_reference","service":"app"},{"code":"missing_restart_policy","service":"app"}]`)
	if err != nil {
		t.Fatalf("Decode() error = %v", err)
	}
	want := []Warning{{Code: CodeMissingRestartPolicy, Service: "app"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Decode() = %#v, want %#v", got, want)
	}
}

func TestDecodeNullAndInvalidJSON(t *testing.T) {
	got, err := Decode("null")
	if err != nil {
		t.Fatalf("Decode(null) error = %v", err)
	}
	if got == nil || len(got) != 0 {
		t.Fatalf("Decode(null) = %#v, want empty non-nil slice", got)
	}

	got, err = Decode("{")
	if err == nil {
		t.Fatal("Decode({) expected error, got nil")
	}
	if got == nil || len(got) != 0 {
		t.Fatalf("Decode({) = %#v, want empty non-nil slice", got)
	}
}
