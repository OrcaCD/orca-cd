package wscrypto

import (
	"fmt"
	"strings"
	"testing"

	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func benchmarkLogChunkMessage(lines int) *messages.ClientMessage {
	lineText := strings.Repeat("a", 128)
	ts := timestamppb.Now()
	logLines := make([]*messages.LogLine, lines)
	for i := range logLines {
		logLines[i] = &messages.LogLine{
			Timestamp: ts,
			Stream:    messages.LogStream_LOG_STREAM_STDOUT,
			Text:      lineText,
		}
	}
	return &messages.ClientMessage{
		Payload: &messages.ClientMessage_ContainerLogsChunk{
			ContainerLogsChunk: &messages.ContainerLogsChunk{
				RequestId: "req-bench-1",
				Lines:     logLines,
			},
		},
	}
}

func BenchmarkSessionEncrypt(b *testing.B) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}

	cases := []struct {
		name string
		msg  *messages.ClientMessage
	}{
		{
			name: "small_ping",
			msg: &messages.ClientMessage{
				Payload: &messages.ClientMessage_Pong{Pong: &messages.PongResponse{Timestamp: 1700000000}},
			},
		},
		{
			name: "log_chunk_16KiB",
			msg:  benchmarkLogChunkMessage(128),
		},
		{
			name: "log_chunk_128KiB",
			msg:  benchmarkLogChunkMessage(1024),
		},
	}

	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			session, err := NewSession(key, RoleAgent)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				env, err := session.Encrypt(tc.msg)
				if err != nil {
					b.Fatal(err)
				}
				_ = env
			}
		})
	}
}

func BenchmarkSessionDecrypt(b *testing.B) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}

	cases := []struct {
		name string
		msg  *messages.ClientMessage
	}{
		{
			name: "small_ping",
			msg: &messages.ClientMessage{
				Payload: &messages.ClientMessage_Pong{Pong: &messages.PongResponse{Timestamp: 1700000000}},
			},
		},
		{
			name: "log_chunk_16KiB",
			msg:  benchmarkLogChunkMessage(128),
		},
		{
			name: "log_chunk_128KiB",
			msg:  benchmarkLogChunkMessage(1024),
		},
	}

	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			sender, err := NewSession(key, RoleAgent)
			if err != nil {
				b.Fatal(err)
			}
			receiver, err := NewSession(key, RoleHub)
			if err != nil {
				b.Fatal(err)
			}
			env, err := sender.Encrypt(tc.msg)
			if err != nil {
				b.Fatal(err)
			}

			var dst messages.ClientMessage
			b.ReportAllocs()
			for b.Loop() {
				receiver.recvCounter = 0
				dst.Reset()
				if err := receiver.Decrypt(env, &dst); err != nil {
					b.Fatal(fmt.Errorf("decrypt: %w", err))
				}
			}
		})
	}
}
