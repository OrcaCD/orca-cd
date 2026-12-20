package routes

import (
	"strings"
	"testing"

	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func benchmarkLogsChunk(lineCount int) *messages.ContainerLogsChunk {
	ts := timestamppb.Now()
	text := strings.Repeat("x", 100)
	lines := make([]*messages.LogLine, lineCount)
	for i := range lines {
		lines[i] = &messages.LogLine{
			Timestamp: ts,
			Stream:    messages.LogStream_LOG_STREAM_STDOUT,
			Text:      text,
		}
	}
	return &messages.ContainerLogsChunk{
		RequestId: "req-1",
		Lines:     lines,
	}
}

func BenchmarkFormatLogDownload(b *testing.B) {
	chunk := benchmarkLogsChunk(1000)
	b.ReportAllocs()
	for b.Loop() {
		_ = formatLogDownload(toLogLineEvents(chunk))
	}
}

func BenchmarkAppendLogDownloadChunk(b *testing.B) {
	chunk := benchmarkLogsChunk(1000)
	var buf []byte
	b.ReportAllocs()
	for b.Loop() {
		buf = appendLogDownloadChunk(buf[:0], chunk)
	}
	_ = buf
}

func BenchmarkToLogLineEvents(b *testing.B) {
	chunk := benchmarkLogsChunk(1000)
	b.ReportAllocs()
	for b.Loop() {
		_ = toLogLineEvents(chunk)
	}
}
