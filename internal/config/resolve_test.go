package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestResolveDiamond(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "config")
	if err := os.Mkdir(config, 0o700); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, filepath.Join(config, "shared.toml"), "priority='shared'\n[service]\nname='web'\n")
	writeConfig(t, filepath.Join(config, "left.yaml"), "priority: left\nservice:\n  port: 8080\n")
	right := filepath.Join(dir, "right.json")
	writeConfig(t, right, `{"priority":"right","service":{"tls":true},"list":[1,2],"nullable":null}`)
	if err := os.Symlink(right, filepath.Join(config, "right.json")); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, filepath.Join(config, ".env"), "priority=production\n")
	final := filepath.Join(config, "final.json")
	writeConfig(t, final, `{"list":[{"replacement":true}]}`)

	m := loadTestManifest(t, dir, fmt.Sprintf(`version = 1
[environments.shared]
layers = ["config/shared.toml"]
schema = "unused-schema.json"
inherit = ["UNUSED"]
exports = { UNUSED = "/old" }
host = { "/common" = "COMMON" }
[environments.left]
imports = ["shared"]
layers = ["config/left.yaml"]
[environments.right]
imports = ["shared"]
layers = ["config/right.json"]
[environments.production]
imports = ["left", "right"]
layers = [%q, "config/.env"]
schema = "production-schema.json"
inherit = ["PATH"]
exports = { PORT = "/service/port" }
host = { "/priority" = "PRIORITY" }
`, final))
	snapshot := map[string]string{"COMMON": "inherited", "PRIORITY": "host", "UNUSED": "never copied"}
	result, err := m.Resolve("production", snapshot)
	if err != nil {
		t.Fatal(err)
	}
	root := result.Root.Map
	assertStringHistory(t, root["priority"], []string{"shared", "left", "shared", "right", "production", "host"})
	assertStringHistory(t, root["common"], []string{"inherited", "inherited"})
	if source := root["priority"].Source; source.Kind != HostSource || source.HostVariable != "PRIORITY" || source.Pointer() != "/priority" {
		t.Errorf("incorrect host provenance: %+v", source)
	}
	history := root["priority"].History()
	if source := history[1].Source; source.File != filepath.Join(config, "left.yaml") || source.Pointer() != "/priority" || source.Line != 1 || source.Column != 11 {
		t.Errorf("incorrect YAML provenance: %+v", source)
	}
	if source := history[3].Source; source.File != filepath.Join(config, "right.json") {
		t.Errorf("incorrect symlink provenance: %+v", source)
	}
	service := root["service"].Map
	if service["name"].String != "web" || service["port"].Int != 8080 || !service["tls"].Bool {
		t.Error("incorrect recursive map merge")
	}
	if v := root["list"]; v.Kind != Array || len(v.Array) != 1 || len(v.History()) != 2 || len(v.History()[0].Array) != 2 {
		t.Error("arrays did not replace atomically")
	}
	if v, ok := root["nullable"]; !ok || v.Kind != Null {
		t.Error("explicit null was lost")
	}
	if _, ok := root["UNUSED"]; ok {
		t.Error("unmapped snapshot entry leaked into resolution")
	}
	opts := result.Options
	if opts.Schema != filepath.Join(dir, "production-schema.json") || !slices.Equal(opts.Inherit, []string{"PATH"}) ||
		len(opts.Exports) != 1 || opts.Exports["PORT"] != "/service/port" {
		t.Errorf("incorrect selected options: %+v", opts)
	}
	opts.Inherit[0], opts.Exports["PORT"] = "CHANGED", "/changed"
	second, err := m.Resolve("production", snapshot)
	if err != nil || second.Options.Exports["PORT"] != "/service/port" || second.Options.Inherit[0] != "PATH" {
		t.Fatal("resolution exposed shared manifest state")
	}
}

func assertStringHistory(t *testing.T, value Value, want []string) {
	t.Helper()
	var got []string
	for _, revision := range value.History() {
		if revision.Kind != String {
			t.Fatal("expected string history")
		}
		got = append(got, revision.String)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("unexpected string history length or order (got %d revisions, want %d)", len(got), len(want))
	}
}

func TestEmptyMapProvenance(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, filepath.Join(dir, "one.json"), `{"files":{},"host":{},"stays":{},"children":{"value":true}}`)
	writeConfig(t, filepath.Join(dir, "two.json"), `{"files":{},"host":{},"stays":{},"children":{}}`)
	writeConfig(t, filepath.Join(dir, "three.yaml"), "files:\n  value: true\n")
	m := loadTestManifest(t, dir, manifestBase+`layers=["one.json","two.json","three.yaml"]
host={ '/host/value'='HOST' }
`)
	result, err := m.Resolve("base", map[string]string{"HOST": "host"})
	if err != nil {
		t.Fatal(err)
	}
	root := result.Root.Map
	for _, key := range []string{"files", "host", "children"} {
		if len(root[key].History()) != 0 || len(root[key].Map["value"].History()) != 1 {
			t.Errorf("stale or missing terminal history for %s", key)
		}
	}
	stays := root["stays"].History()
	if len(stays) != 2 || !strings.HasSuffix(stays[0].Source.File, "one.json") || !strings.HasSuffix(stays[1].Source.File, "two.json") {
		t.Error("empty map history missing")
	}
	var pointers []string
	result.Root.WalkTerminals(func(v Value) { pointers = append(pointers, v.Source.Pointer()) })
	if want := []string{"/children/value", "/files/value", "/host/value", "/stays"}; !slices.Equal(want, pointers) {
		t.Errorf("resolved pointers = %q, want %q", pointers, want)
	}
}

func TestResolutionErrors(t *testing.T) {
	for _, tt := range []struct {
		name, a, b, host string
		want             error
	}{
		{"null override", `{"x":null}`, `{"x":"value"}`, "", errTypeConflict},
		{"override with null", `{"x":"value"}`, `{"x":null}`, "", errTypeConflict},
		{"float versus integer", `{"x":1.0}`, `{"x":1}`, "", errTypeConflict},
		{"empty map versus scalar", `{"x":{}}`, `{"x":1}`, "", errTypeConflict},
		{"nested conflict", `{"n":{"CONFIDENTIAL_INPUT_SENTINEL":1}}`, `{"n":{"CONFIDENTIAL_INPUT_SENTINEL":false}}`, "", errTypeConflict},
		{"array parent", `{"a":[{"x":"value"}]}`, "{}", "host={ '/a/0/x'='VAR' }", errHostParent},
		{"scalar parent", `{"a":"value"}`, "{}", "host={ '/a/x'='VAR' }", errHostParent},
		{"host leaf type conflict", `{"a":null}`, "{}", "host={ '/a'='VAR' }", errTypeConflict},
		{"malformed reserved scheme", `{"key":"secret://other/CONFIDENTIAL_INPUT_SENTINEL"}`, "{}", "", errReference},
		{"malformed reserved name", `{"key":"secret://env/CONFIDENTIAL_INPUT_SENTINEL?query"}`, "{}", "", errReference},
		{"array descendant reference", `{"list":[{"nested":{"v":"secret://env/CONFIDENTIAL_INPUT_SENTINEL"}}]}`, "{}", "", errArrayReference},
		{"deterministic invalid value", `{"a":"secret://env/","z":["secret://env/NAME"]}`, "{}", "", errReference},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeConfig(t, filepath.Join(dir, "a.json"), tt.a)
			writeConfig(t, filepath.Join(dir, "b.json"), tt.b)
			m := loadTestManifest(t, dir, manifestBase+"layers=['a.json','b.json']\n"+tt.host)
			for range 4 {
				_, err := m.Resolve("base", map[string]string{"VAR": confidential})
				if !errors.Is(err, tt.want) || strings.Contains(err.Error(), confidential) {
					t.Fatalf("resolution returned %v, expected %v without input excerpts", err, tt.want)
				}
			}
		})
	}
}

func TestHostIsolationAndSecretSensitivity(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OVERRIDE", "ambient")
	writeConfig(t, filepath.Join(dir, "initial.env"), "token=initial\n")
	writeConfig(t, filepath.Join(dir, "ref.toml"), "token='secret://env/DB_TOKEN'\n[nested]\nkey='secret://env/UNKNOWN_TEST_SECRET'\n")
	writeConfig(t, filepath.Join(dir, "literal.env"), "token=ordinary\n")
	m := loadTestManifest(t, dir, manifestBase+`layers=['initial.env','ref.toml','literal.env']
host={ '/a~1b/~01'='FIRST', '/a~1b/~0'='SECOND', '/token'='OVERRIDE', '/'='EMPTY' }
`)
	_, err := m.Resolve("base", map[string]string{"FIRST": "", "SECOND": "", "EMPTY": ""})
	if !errors.Is(err, errMissingHost) {
		t.Fatalf("ambient variable used: %v", err)
	}
	_, err = m.Resolve("base", nil)
	if !errors.Is(err, errMissingHost) || !strings.Contains(err.Error(), `"EMPTY"`) {
		t.Fatalf("host mappings were applied out of pointer order: %v", err)
	}
	host := map[string]string{"FIRST": "secret://env/HOST_ONLY", "SECOND": "", "OVERRIDE": "explicit", "EMPTY": ""}
	result, err := m.Resolve("base", host)
	if err != nil {
		t.Fatal(err)
	}
	root := result.Root.Map
	token := root["token"]
	assertStringHistory(t, token, []string{"initial", "secret://env/DB_TOKEN", "ordinary", "explicit"})
	history := token.History()
	if !token.Sensitive || token.Reference != "" || history[1].Reference != "DB_TOKEN" || !history[0].Sensitive || !history[2].Sensitive {
		t.Error("sticky sensitivity or reference metadata lost")
	}
	if v := root["nested"].Map["key"]; v.Reference != "UNKNOWN_TEST_SECRET" || !v.Sensitive || v.Kind != String {
		t.Error("nested reference failed to resolve as a marked string")
	}

	first := root["a/b"].Map["~1"]
	if first.Sensitive || first.Reference != "" || first.String != host["FIRST"] || first.Source.Pointer() != "/a~1b/~01" {
		t.Error("host secret-like string or pointer changed")
	}
	if v := root[""]; v.Kind != String || v.String != "" || v.Source.Pointer() != "/" {
		t.Error("empty host value or literal empty key lost")
	}
	host["FIRST"] = "\xff"
	if _, err := m.Resolve("base", host); !errors.Is(err, errHostUTF8) {
		t.Fatalf("invalid host UTF-8: %v", err)
	}
}

func TestImportCycles(t *testing.T) {
	m := loadTestManifest(t, t.TempDir(), `version=1
[environments.good]
[environments.self]
imports=['self']
[environments.a]
imports=['b']
[environments.b]
imports=['c']
[environments.c]
imports=['a']
`)
	for _, name := range []string{"self", "a", "b", "c"} {
		if _, err := m.Resolve(name, nil); !errors.Is(err, errImportCycle) {
			t.Errorf("cycle %s: %v", name, err)
		}
	}
	result, err := m.Resolve("good", nil)
	if err != nil || result.Root.Kind != Map || len(result.Root.Map) != 0 || result.Root.Source.File != m.file {
		t.Fatalf("empty environment did not resolve: %v", err)
	}
}
