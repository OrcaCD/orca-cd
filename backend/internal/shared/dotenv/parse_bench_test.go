package dotenv

import (
	"fmt"
	"strings"
	"testing"
)

func benchmarkDotenvText(entries int) string {
	var b strings.Builder
	for i := range entries {
		switch i % 4 {
		case 0:
			fmt.Fprintf(&b, "# orcacd:public\nPUBLIC_KEY_%04d=value-%d\n", i, i)
		case 1:
			fmt.Fprintf(&b, "SECRET_KEY_%04d=\"quoted value with spaces %d\"\n", i, i)
		case 2:
			fmt.Fprintf(&b, "ESCAPED_KEY_%04d=\"line1\\nline2\\t\\$var-%d\"\n", i, i)
		case 3:
			fmt.Fprintf(&b, "export EXPORTED_KEY_%04d=plain_value_%d # inline comment\n", i, i)
		}
	}
	return b.String()
}

func BenchmarkParse(b *testing.B) {
	for _, n := range []int{20, 200, 1000} {
		text := benchmarkDotenvText(n)
		b.Run(fmt.Sprintf("entries=%d", n), func(b *testing.B) {
			b.SetBytes(int64(len(text)))
			b.ReportAllocs()
			for b.Loop() {
				_ = Parse(text)
			}
		})
	}
}
