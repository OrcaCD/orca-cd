package logger

import (
	"io"
	"os"
	"time"

	"github.com/rs/zerolog"
)

// New returns a logger that writes warnings and errors to stderr and
// everything else to stdout, so log collectors can tell them apart.
func New(service string, logJSON bool) zerolog.Logger {
	var out, errOut io.Writer = os.Stdout, os.Stderr
	if !logJSON {
		out = zerolog.ConsoleWriter{Out: out, TimeFormat: time.RFC3339}
		errOut = zerolog.ConsoleWriter{Out: errOut, TimeFormat: time.RFC3339}
	}
	return zerolog.New(splitWriter{out: out, errOut: errOut}).
		With().Timestamp().Str("service", service).Logger()
}

type splitWriter struct {
	out    io.Writer
	errOut io.Writer
}

func (w splitWriter) Write(p []byte) (int, error) {
	return w.out.Write(p)
}

func (w splitWriter) WriteLevel(level zerolog.Level, p []byte) (int, error) {
	// NoLevel sorts above the error levels, so it has to be excluded explicitly.
	if level >= zerolog.WarnLevel && level != zerolog.NoLevel {
		return w.errOut.Write(p)
	}
	return w.out.Write(p)
}
