package dotenv

import (
	"fmt"
	"testing"
)

func BenchmarkDocString(b *testing.B) {
	for _, n := range []int{20, 200, 1000} {
		doc := Parse(benchmarkDotenvText(n))
		b.Run(fmt.Sprintf("entries=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = doc.String()
			}
		})
	}
}

func BenchmarkDocEntries(b *testing.B) {
	for _, n := range []int{20, 200, 1000} {
		doc := Parse(benchmarkDotenvText(n))
		b.Run(fmt.Sprintf("entries=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = doc.Entries()
			}
		})
	}
}

func BenchmarkDocSet(b *testing.B) {
	baseText := benchmarkDotenvText(500)
	b.Run("update_existing", func(b *testing.B) {
		doc := Parse(baseText)
		b.ReportAllocs()
		i := 0
		for b.Loop() {
			doc.Set("SECRET_KEY_0250", fmt.Sprintf("updated value %d", i), false)
			i++
		}
	})
}
