package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExpansionLimits(t *testing.T) {
	for _, tt := range []struct {
		name  string
		limit int
		input func(int) string
		want  error
	}{
		{
			"file layers", MaxFileLayers,
			func(n int) string {
				return manifestBase + "layers=[" + strings.Repeat("'empty.json',", n) + "]"
			},
			errFileLayers,
		},
		{
			"environment visits", MaxEnvironmentVisits,
			func(n int) string {
				return manifestBase + "imports=[" + strings.Repeat("'shared',", n-1) + "]\n[environments.shared]"
			},
			errEnvironmentVisits,
		},
		{
			"import depth", MaxImportDepth,
			func(n int) string {
				var b strings.Builder
				b.WriteString(manifestBase + "imports=['env1']\n")
				for i := 1; i < n; i++ {
					fmt.Fprintf(&b, "[environments.env%d]\n", i)
					if i < n-1 {
						fmt.Fprintf(&b, "imports=['env%d']\n", i+1)
					}
				}
				return b.String()
			},
			errImportDepth,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeConfig(t, filepath.Join(dir, "empty.json"), "{}")
			m := loadTestManifest(t, dir, tt.input(tt.limit))
			result, err := m.Resolve("base", nil)
			if err != nil {
				t.Fatalf("at limit: %v", err)
			}
			if tt.want == errFileLayers && len(result.Root.History()) != MaxFileLayers {
				t.Error("repeated file layers did not each contribute history")
			}
			m = loadTestManifest(t, dir, tt.input(tt.limit+1))
			if _, err := m.Resolve("base", nil); !errors.Is(err, tt.want) {
				t.Fatalf("over limit: %v", err)
			}
		})
	}
}

func TestCumulativeFileBytes(t *testing.T) {
	dir := t.TempDir()
	m := loadTestManifest(t, dir, manifestBase+`imports=['shared','shared','shared','shared','shared','shared','shared',
		'shared','shared','shared','shared','shared','shared','shared','shared']
layers=['tail.json']
[environments.shared]
layers=['large.json']
`)
	large, tail := filepath.Join(dir, "large.json"), filepath.Join(dir, "tail.json")
	writeConfig(t, large, "{}"+strings.Repeat(" ", MaxInputBytes-2))
	tailSize := MaxResolutionBytes - 15*MaxInputBytes - m.bytes
	// The extra byte exceeds only the cumulative budget. The tail is
	// malformed so this also verifies that the byte check precedes parsing.
	writeConfig(t, tail, strings.Repeat(" ", tailSize+1))
	if _, err := m.Resolve("base", nil); !errors.Is(err, errCumulativeBytes) {
		t.Fatalf("over cumulative byte limit: %v", err)
	}
	writeConfig(t, tail, "{}"+strings.Repeat(" ", tailSize-2))
	result, err := m.Resolve("base", nil)
	if err != nil || len(result.Root.History()) != 16 {
		t.Fatalf("at cumulative byte limit: %v", err)
	}
	writeConfig(t, large, "{}"+strings.Repeat(" ", MaxInputBytes-1))
	if _, err := m.Resolve("base", nil); err == nil || !strings.Contains(err.Error(), "4 MiB") {
		t.Fatalf("over per-file byte limit: %v", err)
	}
	bigManifest := filepath.Join(dir, "big.toml")
	writeConfig(t, bigManifest, manifestBase+strings.Repeat(" ", MaxInputBytes-len(manifestBase)+1))
	if _, err := LoadManifest(bigManifest); err == nil || !strings.Contains(err.Error(), "4 MiB") {
		t.Fatalf("over manifest byte limit: %v", err)
	}
}

func TestCumulativeNodes(t *testing.T) {
	dir := t.TempDir()
	m := loadTestManifest(t, dir, manifestBase+`imports=['shared','shared']
layers=['tail.json']
host={ '/nested/value'='VAR' }
[environments.shared]
layers=['large.json']
`)
	large, tail := filepath.Join(dir, "large.json"), filepath.Join(dir, "tail.json")
	const largeNodes = 40_000
	writeConfig(t, large, zeroArray(largeNodes))
	tailNodes := MaxNodes - m.nodes - 2*largeNodes - 2 // Two host values, including the missing map.
	writeConfig(t, tail, zeroArray(tailNodes))
	result, err := m.Resolve("base", map[string]string{"VAR": ""})
	if err != nil || len(result.Root.Map["x"].History()) != 3 {
		t.Fatalf("at node limit: %v", err)
	}
	for _, extra := range []int{1, 3} {
		writeConfig(t, tail, zeroArray(tailNodes+extra))
		if _, err := m.Resolve("base", map[string]string{"VAR": ""}); !errors.Is(err, errCumulativeNodes) {
			t.Fatalf("over node limit by %d: %v", extra, err)
		}
	}
}

func zeroArray(nodes int) string {
	return `{"x":[` + strings.Repeat("0,", nodes-3) + `0]}`
}

func TestResolvedDepth(t *testing.T) {
	dir := t.TempDir()
	makeManifest := func(depth int) string {
		return manifestBase + fmt.Sprintf("host={ %q='VAR' }", strings.Repeat("/x", depth-1))
	}
	m := loadTestManifest(t, dir, makeManifest(MaxDepth))
	result, err := m.Resolve("base", map[string]string{"VAR": "leaf"})
	if err != nil {
		t.Fatal(err)
	}
	leaf := result.Root
	for range MaxDepth - 1 {
		leaf = leaf.Map["x"]
	}
	if leaf.Kind != String || leaf.String != "leaf" || strings.Count(leaf.Source.Pointer(), "/") != MaxDepth-1 {
		t.Error("missing host value at depth limit")
	}
	file := filepath.Join(dir, "stratum.toml")
	writeConfig(t, file, makeManifest(MaxDepth+1))
	if _, err := LoadManifest(file); !errors.Is(err, errDepth) {
		t.Fatalf("over depth limit: %v", err)
	}
}

func TestMissingAndNonregularLayers(t *testing.T) {
	dir := t.TempDir()
	m := loadTestManifest(t, dir, manifestBase+"layers=['missing.json']")
	if _, err := m.Resolve("base", nil); err == nil || !strings.Contains(err.Error(), "cannot open file") {
		t.Fatalf("missing layer: %v", err)
	}
	if err := os.Mkdir(filepath.Join(dir, "missing.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Resolve("base", nil); err == nil || !strings.Contains(err.Error(), "expected a regular file") {
		t.Fatalf("nonregular layer: %v", err)
	}
}
