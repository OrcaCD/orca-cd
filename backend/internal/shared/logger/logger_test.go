package logger

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/rs/zerolog"
)

// captureOutput points the shared output at buffers and sets the global level
// for the duration of the test.
func captureOutput(t *testing.T, logJSON bool, level zerolog.Level) (stdout, stderr *bytes.Buffer) {
	t.Helper()
	previous := current.Load()
	previousLevel := zerolog.GlobalLevel()
	t.Cleanup(func() {
		current.Store(previous)
		zerolog.SetGlobalLevel(previousLevel)
	})

	stdout, stderr = &bytes.Buffer{}, &bytes.Buffer{}
	configure(stdout, stderr, logJSON)
	zerolog.SetGlobalLevel(level)
	return stdout, stderr
}

func TestNew_JSONMode(t *testing.T) {
	stdout, _ := captureOutput(t, true, zerolog.TraceLevel)

	l := New("hub")
	l.Info().Msg("test message")

	var entry map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &entry); err != nil {
		t.Fatalf("expected valid JSON output, got: %s (parse error: %v)", stdout.String(), err)
	}
	if entry["service"] != "hub" {
		t.Errorf("expected service=hub, got %v", entry["service"])
	}
	if entry["message"] != "test message" {
		t.Errorf("expected message, got %v", entry["message"])
	}
	if _, ok := entry["time"]; !ok {
		t.Error("expected 'time' field in JSON output")
	}
}

func TestNew_TextMode(t *testing.T) {
	stdout, _ := captureOutput(t, false, zerolog.TraceLevel)

	l := New("agent")
	l.Info().Msg("test message")

	out := strings.TrimSpace(stdout.String())
	if strings.HasPrefix(out, "{") {
		t.Errorf("expected human-readable output, got JSON-like: %s", out)
	}
	if !strings.Contains(out, "agent") || !strings.Contains(out, "test message") {
		t.Errorf("expected service name and message in output, got: %s", out)
	}
}

func TestNew_SplitsOutputByLevel(t *testing.T) {
	for _, logJSON := range []bool{true, false} {
		stdout, stderr := captureOutput(t, logJSON, zerolog.TraceLevel)

		l := New("hub")
		l.Trace().Msg("trace-msg")
		l.Debug().Msg("debug-msg")
		l.Info().Msg("info-msg")
		l.Log().Msg("nolevel-msg")
		l.Warn().Msg("warn-msg")
		l.Error().Msg("error-msg")

		for _, msg := range []string{"trace-msg", "debug-msg", "info-msg", "nolevel-msg"} {
			if !strings.Contains(stdout.String(), msg) || strings.Contains(stderr.String(), msg) {
				t.Errorf("logJSON=%v: expected %q only on stdout\nstdout: %s\nstderr: %s", logJSON, msg, stdout, stderr)
			}
		}
		for _, msg := range []string{"warn-msg", "error-msg"} {
			if !strings.Contains(stderr.String(), msg) || strings.Contains(stdout.String(), msg) {
				t.Errorf("logJSON=%v: expected %q only on stderr\nstdout: %s\nstderr: %s", logJSON, msg, stdout, stderr)
			}
		}
	}
}

func TestConfigure_AppliesToExistingLoggers(t *testing.T) {
	l := New("rollback")

	stdout, _ := captureOutput(t, true, zerolog.TraceLevel)
	l.Info().Msg("after configure")

	var entry map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &entry); err != nil {
		t.Fatalf("expected a logger created before Configure to write JSON, got: %s", stdout.String())
	}
	if entry["service"] != "rollback" {
		t.Errorf("expected service=rollback, got %v", entry["service"])
	}
}

func TestConfigure_FiltersByLevel(t *testing.T) {
	l := New("hub")
	stdout, stderr := captureOutput(t, true, zerolog.WarnLevel)

	l.Debug().Msg("debug")
	l.Info().Msg("info")
	l.Warn().Msg("warn")
	l.Error().Msg("error")

	if stdout.Len() != 0 {
		t.Errorf("expected debug and info to be filtered, got: %s", stdout.String())
	}
	for _, kept := range []string{`"warn"`, `"error"`} {
		if !strings.Contains(stderr.String(), `"message":`+kept) {
			t.Errorf("expected %s in output, got: %s", kept, stderr.String())
		}
	}
}

func TestConfigure_SetsGlobalLevel(t *testing.T) {
	previous := current.Load()
	previousLevel := zerolog.GlobalLevel()
	t.Cleanup(func() {
		current.Store(previous)
		zerolog.SetGlobalLevel(previousLevel)
	})

	Configure(true, zerolog.ErrorLevel)

	if got := zerolog.GlobalLevel(); got != zerolog.ErrorLevel {
		t.Errorf("expected global level %v, got %v", zerolog.ErrorLevel, got)
	}
}

func TestConfigure_DerivedLoggerKeepsFields(t *testing.T) {
	stdout, _ := captureOutput(t, true, zerolog.TraceLevel)

	l := New("hub").With().Str("component", "gorm").Logger()
	l.Info().Msg("x")

	var entry map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &entry); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if entry["service"] != "hub" || entry["component"] != "gorm" {
		t.Errorf("expected service=hub and component=gorm, got %v", entry)
	}
}
