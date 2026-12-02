package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChildEnvironmentAmplification(t *testing.T) {
	const valueBytes = 1 << 20
	root := Value{Kind: Map, Map: map[string]Value{"value": {Kind: String, String: strings.Repeat("x", valueBytes)}}}
	opts := EnvironmentOptions{Exports: make(map[string]string)}
	for i := range MaxResolutionBytes / valueBytes {
		opts.Exports[fmt.Sprintf("VALUE_%d", i)] = "/value"
	}
	// The referenced payload is shared; the child representation repeats it.
	// Delimiters, names and terminating NUL bytes also use space.
	got, err := ChildEnvironment(root, opts, nil)
	if err == nil || got != nil || !strings.Contains(err.Error(), "child environment exceeds") {
		t.Fatalf("expanded environment was not rejected: %d entries, %v", len(got), err)
	}
}

func TestManifestPreservesSymlinkParentTraversal(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"deeper", "deeper/target"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(dir, "deeper", "target"), filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	manifestPath := dir + "/link/../stratum.toml"
	writeConfig(t, dir+"/stratum.toml", manifestBase+"layers=['link/../layer.json']")
	writeConfig(t, dir+"/deeper/stratum.toml", manifestBase+"layers=['layer.json']")
	writeConfig(t, dir+"/layer.json", `{"value":"incorrect"}`)
	writeConfig(t, dir+"/deeper/layer.json", `{"value":"correct"}`)
	t.Chdir(dir)
	for _, path := range []string{manifestPath, dir + "/stratum.toml", "link/../stratum.toml"} {
		m, err := LoadManifest(path)
		if err != nil {
			t.Fatal(err)
		}
		res, err := m.Resolve("base", nil)
		if err != nil {
			t.Fatal(err)
		}
		got := res.Root.Map["value"]
		if got.String != "correct" || got.Source.File != dir+"/link/../layer.json" {
			t.Errorf("incorrect traversal or provenance for %q", path)
		}
	}
}

func TestRecursiveSchemaProgressAndSafeFailure(t *testing.T) {
	file := filepath.Join(t.TempDir(), "schema.json")
	writeConfig(t, file, `{"$defs":{"node":{"type":"object","properties":{"next":{"$ref":"#/$defs/node"},"value":{"type":"integer"}}}},"$ref":"#/$defs/node"}`)
	schema, err := loadSchema(file, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		value string
		want  error
	}{
		{"42", nil},
		{`"PRIVATE_VALUE_SENTINEL"`, errSchemaInvalid},
	} {
		data := strings.Repeat(`{"next":`, 32) + `{"value":` + tc.value + strings.Repeat("}", 33)
		root, err := Parse("recursive.json", []byte(data))
		if err != nil {
			t.Fatal(err)
		}
		err = validateSchema(schema, root)
		if !errors.Is(err, tc.want) || err != nil && strings.Contains(err.Error(), "PRIVATE_VALUE_SENTINEL") {
			t.Fatalf("recursive validation: %v", err)
		}
	}

	writeConfig(t, file, `{"$ref":"#"}`)
	schema, err = loadSchema(file, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateSchema(schema, Value{Kind: Map}); !errors.Is(err, errSchemaInvalid) {
		t.Fatalf("non-progressing reference: %v", err)
	}
}

func TestHistoryProjectionDoesNotRewriteStoredRevisions(t *testing.T) {
	value := Value{Kind: String, String: "winner", Sensitive: true, previous: []Value{
		{Kind: String, String: "previous"},
	}}
	history := value.History()
	if len(history) != 2 || history[0].String != "previous" || history[1].String != "winner" ||
		!history[0].Sensitive || !history[1].Sensitive {
		t.Fatal("history lost order or sticky sensitivity")
	}
	history[0].String = "changed"
	if value.previous[0].String != "previous" || value.previous[0].Sensitive {
		t.Fatal("history projection mutated stored provenance")
	}
}
