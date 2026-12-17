// Package logger creates the loggers of the hub and the agent. All of them
// write through one shared output, so Configure applies the format and level
// to every logger, including the package-level ones created before the
// configuration was loaded.
package logger

import (
	"io"
	"os"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"
)

type output struct {
	out    io.Writer
	errOut io.Writer
}

var current atomic.Pointer[output]

func init() {
	configure(os.Stdout, os.Stderr, false)
}

// Configure sets the format and minimum level of all loggers created by New.
// Warnings and errors go to stderr and everything else to stdout, so log
// collectors can tell them apart.
func Configure(logJSON bool, level zerolog.Level) {
	configure(os.Stdout, os.Stderr, logJSON)
	zerolog.SetGlobalLevel(level)
}

func configure(out, errOut io.Writer, logJSON bool) {
	if !logJSON {
		out = zerolog.ConsoleWriter{Out: out, TimeFormat: time.RFC3339}
		errOut = zerolog.ConsoleWriter{Out: errOut, TimeFormat: time.RFC3339}
	}
	current.Store(&output{out: out, errOut: errOut})
}

// New returns a logger that tags its entries with the given service name.
func New(service string) zerolog.Logger {
	return zerolog.New(sharedWriter{}).With().Timestamp().Str("service", service).Logger()
}

// sharedWriter looks up the configured output on every write, so loggers
// created before Configure follow it as well.
type sharedWriter struct{}

func (sharedWriter) Write(p []byte) (int, error) {
	return current.Load().out.Write(p)
}

func (sharedWriter) WriteLevel(level zerolog.Level, p []byte) (int, error) {
	o := current.Load()
	// NoLevel sorts above the error levels, so it has to be excluded explicitly.
	if level >= zerolog.WarnLevel && level != zerolog.NoLevel {
		return o.errOut.Write(p)
	}
	return o.out.Write(p)
}
