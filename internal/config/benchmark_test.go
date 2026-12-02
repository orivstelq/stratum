package config

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	benchmarkKeys   = 5000
	benchmarkLayers = 10
)

func benchmarkData(format string, offset int) []byte {
	var out strings.Builder
	if format == "json" {
		out.WriteByte('{')
	}
	for i := range benchmarkKeys {
		switch format {
		case "json":
			if i != 0 {
				out.WriteByte(',')
			}
			fmt.Fprintf(&out, `"key%05d":%d`, i, offset+i)
		case "toml", "env":
			fmt.Fprintf(&out, "key%05d=%d\n", i, offset+i)
		case "yaml":
			fmt.Fprintf(&out, "key%05d: %d\n", i, offset+i)
		}
	}
	if format == "json" {
		out.WriteByte('}')
	}
	return []byte(out.String())
}

func BenchmarkParse5000Keys(b *testing.B) {
	for _, format := range []string{"json", "toml", "yaml", "env"} {
		b.Run(format, func(b *testing.B) {
			data := benchmarkData(format, 0)
			b.SetBytes(int64(len(data)))
			b.ReportAllocs()
			for b.Loop() {
				root, err := Parse("layer."+format, data)
				if err != nil || len(root.Map) != benchmarkKeys {
					b.Fatalf("parse failed: %v", err)
				}
			}
		})
	}
}

func benchmarkParsedLayers(b *testing.B) []Value {
	b.Helper()
	layers := make([]Value, benchmarkLayers)
	for i := range layers {
		root, err := Parse(fmt.Sprintf("layer-%02d.json", i), benchmarkData("json", i))
		if err != nil {
			b.Fatal(err)
		}
		layers[i] = root
	}
	return layers
}

func mergeBenchmarkLayers(b *testing.B, root *Value, layers []Value) {
	b.Helper()
	for _, layer := range layers {
		if err := merge(root, layer); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkMerge10Layers5000Keys(b *testing.B) {
	layers := benchmarkParsedLayers(b)
	b.ReportAllocs()
	for b.Loop() {
		b.StopTimer()
		root := layers[0]
		// All generated keys are flat. A root map copy isolates each iteration.
		root.Map = maps.Clone(root.Map)
		b.StartTimer()
		mergeBenchmarkLayers(b, &root, layers[1:])
		if len(root.Map) != benchmarkKeys || len(root.Map["key00000"].previous) != benchmarkLayers-1 {
			b.Fatal("merge did not preserve provenance")
		}
	}
}

func BenchmarkResolveFileBacked10Layers5000Keys(b *testing.B) {
	dir := b.TempDir()
	var manifest strings.Builder
	manifest.WriteString(manifestBase)
	manifest.WriteString("layers=[")
	for i := range benchmarkLayers {
		name := fmt.Sprintf("layer-%02d.json", i)
		if err := os.WriteFile(filepath.Join(dir, name), benchmarkData("json", i), 0o600); err != nil {
			b.Fatal(err)
		}
		fmt.Fprintf(&manifest, "%q,", name)
	}
	manifest.WriteByte(']')
	file := filepath.Join(dir, "stratum.toml")
	if err := os.WriteFile(file, []byte(manifest.String()), 0o600); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		loaded, err := LoadManifest(file)
		if err != nil {
			b.Fatal(err)
		}
		result, err := loaded.Resolve("base", nil)
		if err != nil || len(result.Root.Map) != benchmarkKeys {
			b.Fatalf("resolution failed: %v", err)
		}
	}
}

func BenchmarkProvenance10Layers5000Keys(b *testing.B) {
	layers := benchmarkParsedLayers(b)
	root := layers[0]
	mergeBenchmarkLayers(b, &root, layers[1:])
	b.ReportAllocs()
	for b.Loop() {
		total := 0
		root.WalkTerminals(func(value Value) {
			total += len(value.Source.Pointer()) + len(value.History())
		})
		if total != benchmarkKeys*(len("/key00000")+benchmarkLayers) {
			b.Fatal("unexpected provenance")
		}
	}
}
