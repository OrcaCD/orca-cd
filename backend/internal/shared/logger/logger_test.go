package logger

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/rs/zerolog"
)

func TestNew_JSONMode_ProducesValidJSON(t *testing.T) {
	l := New("hub", true)

	var buf bytes.Buffer
	ll := l.Output(&buf)
	ll.Info().Msg("test message")

	var entry map[string]any
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("expected valid JSON output, got: %s (parse error: %v)", buf.String(), err)
	}
}

func TestNew_JSONMode_IncludesServiceField(t *testing.T) {
	l := New("hub", true)

	var buf bytes.Buffer
	ll := l.Output(&buf)
	ll.Info().Msg("test message")

	var entry map[string]any
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if entry["service"] != "hub" {
		t.Errorf("expected service=hub, got %v", entry["service"])
	}
}

func TestNew_JSONMode_IncludesTimestamp(t *testing.T) {
	l := New("hub", true)

	var buf bytes.Buffer
	ll := l.Output(&buf)
	ll.Info().Msg("test message")

	var entry map[string]any
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if _, ok := entry["time"]; !ok {
		t.Error("expected 'time' field in JSON output")
	}
}

// captureOutput swaps os.Stdout and os.Stderr while the logger is created and
// used, because New picks its destinations at construction time.
func captureOutput(t *testing.T, fn func()) (stdout, stderr string) {
	t.Helper()
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	origStdout, origStderr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = outW, errW
	defer func() { os.Stdout, os.Stderr = origStdout, origStderr }()

	fn()

	read := func(r, w *os.File) string {
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if _, err := io.Copy(&buf, r); err != nil {
			t.Fatal(err)
		}
		if err := r.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	return read(outR, outW), read(errR, errW)
}

func TestNew_TextMode_IsNotRawJSON(t *testing.T) {
	stdout, _ := captureOutput(t, func() {
		l := New("agent", false)
		l.Info().Msg("test message")
	})

	if !strings.Contains(stdout, "test message") {
		t.Fatalf("expected message on stdout, got: %q", stdout)
	}
	if strings.HasPrefix(strings.TrimSpace(stdout), "{") {
		t.Errorf("expected human-readable output, got JSON-like: %s", stdout)
	}
}

func TestNew_SplitsOutputByLevel(t *testing.T) {
	for _, logJSON := range []bool{true, false} {
		stdout, stderr := captureOutput(t, func() {
			l := New("hub", logJSON).Level(zerolog.TraceLevel)
			l.Trace().Msg("trace-msg")
			l.Debug().Msg("debug-msg")
			l.Info().Msg("info-msg")
			l.Log().Msg("nolevel-msg")
			l.Warn().Msg("warn-msg")
			l.Error().Msg("error-msg")
		})

		for _, msg := range []string{"trace-msg", "debug-msg", "info-msg", "nolevel-msg"} {
			if !strings.Contains(stdout, msg) || strings.Contains(stderr, msg) {
				t.Errorf("logJSON=%v: expected %q only on stdout\nstdout: %s\nstderr: %s", logJSON, msg, stdout, stderr)
			}
		}
		for _, msg := range []string{"warn-msg", "error-msg"} {
			if !strings.Contains(stderr, msg) || strings.Contains(stdout, msg) {
				t.Errorf("logJSON=%v: expected %q only on stderr\nstdout: %s\nstderr: %s", logJSON, msg, stdout, stderr)
			}
		}
	}
}

func TestNew_TextMode_IncludesServiceValue(t *testing.T) {
	l := New("agent", false)

	var buf bytes.Buffer
	ll := l.Output(&buf)
	ll.Info().Msg("test message")

	if !strings.Contains(buf.String(), "agent") {
		t.Errorf("expected service name in output, got: %s", buf.String())
	}
}

func TestNew_DifferentServiceNames(t *testing.T) {
	for _, svc := range []string{"hub", "agent", "my-service"} {
		l := New(svc, true)

		var buf bytes.Buffer
		ll := l.Output(&buf)
		ll.Info().Msg("x")

		var entry map[string]any
		if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
			t.Fatalf("invalid JSON for service %q: %v", svc, err)
		}
		if entry["service"] != svc {
			t.Errorf("service %q: expected service=%q, got %v", svc, svc, entry["service"])
		}
	}
}
