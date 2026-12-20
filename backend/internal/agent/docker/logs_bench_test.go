package docker

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	messages "github.com/OrcaCD/orca-cd/internal/proto"
)

func benchmarkDockerLogPayload(lines int, msgLen int) []byte {
	var buf bytes.Buffer
	msg := strings.Repeat("x", msgLen)
	for i := range lines {
		fmt.Fprintf(&buf, "2026-01-02T03:04:%02d.123456789Z INFO request=%d %s\n", i%60, i, msg)
	}
	return buf.Bytes()
}

func BenchmarkLineWriterWrite(b *testing.B) {
	for _, tc := range []struct {
		name   string
		lines  int
		msgLen int
	}{
		{"lines=100_len=80", 100, 80},
		{"lines=1000_len=120", 1000, 120},
	} {
		payload := benchmarkDockerLogPayload(tc.lines, tc.msgLen)
		b.Run(tc.name, func(b *testing.B) {
			b.SetBytes(int64(len(payload)))
			b.ReportAllocs()
			w := &lineWriter{
				stream: messages.LogStream_LOG_STREAM_STDOUT,
				emit:   func(*messages.LogLine) error { return nil },
			}
			for b.Loop() {
				if _, err := w.Write(payload); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkSplitLogTimestamp(b *testing.B) {
	line := []byte("2026-01-02T03:04:05.123456789Z INFO server started listening on :8080")
	b.ReportAllocs()
	for b.Loop() {
		_, _ = splitLogTimestamp(line)
	}
}
