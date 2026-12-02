package inspect

import (
	"fmt"
	"strings"
	"testing"

	"github.com/orivstelq/stratum/internal/config"
)

func BenchmarkStructuralDiff5000Keys(b *testing.B) {
	const keys = 5000
	fixture := func(after bool) config.Value {
		var out strings.Builder
		out.WriteByte('{')
		for i := range keys {
			if i != 0 {
				out.WriteByte(',')
			}
			n := i
			if after && i%10 == 0 {
				n++
			}
			fmt.Fprintf(&out, `"key%05d":[%d,{"enabled":true}]`, i, n)
		}
		out.WriteByte('}')
		root, err := config.Parse("layer.json", []byte(out.String()))
		if err != nil {
			b.Fatal(err)
		}
		return root
	}
	before, after := fixture(false), fixture(true)
	b.ReportAllocs()
	for b.Loop() {
		n := 0
		for range Diff(before, after) {
			n++
		}
		if n != keys/10 {
			b.Fatalf("unexpected diff count: %d", n)
		}
	}
}
