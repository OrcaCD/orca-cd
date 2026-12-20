package middleware

import (
	"testing"
	"time"

	"golang.org/x/time/rate"
)

func BenchmarkClientKey(b *testing.B) {
	for _, tc := range []struct {
		name string
		ip   string
	}{
		{"ipv4", "203.0.113.42"},
		{"ipv6", "2001:db8:abcd:0012:1234:5678:9abc:def0"},
		{"user_uuid", "0195a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = ClientKey(tc.ip)
			}
		})
	}
}

func BenchmarkRateLimiterGet(b *testing.B) {
	for _, tc := range []struct {
		name string
		key  string
	}{
		{"ipv4", "203.0.113.42"},
		{"ipv6", "2001:db8:abcd:0012:1234:5678:9abc:def0"},
		{"user_uuid", "0195a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			rl := newRateLimiter(rate.Every(time.Second), 20)
			_ = rl.get(tc.key)
			b.ReportAllocs()
			for b.Loop() {
				_ = rl.get(tc.key)
			}
		})
	}
}

func BenchmarkRateLimiterGetKey(b *testing.B) {
	rl := newRateLimiter(rate.Every(time.Second), 20)
	const userID = "0195a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"
	_ = rl.getKey(userID)
	b.ReportAllocs()
	for b.Loop() {
		_ = rl.getKey(userID)
	}
}
