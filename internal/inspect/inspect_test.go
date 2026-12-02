package inspect

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/orivstelq/stratum/internal/config"
)

func parse(t *testing.T, file, data string) config.Value {
	t.Helper()
	v, err := config.Parse(file, []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestExplainPointers(t *testing.T) {
	root := parse(t, "layer.json", `{"":null,"x":{"~key/part":{}},"list":[1,1.0],"zero":0}`)
	for _, tt := range []struct {
		path, kind, diagnostic string
	}{
		{path: "/", kind: "null"},
		{path: "/x/~0key~1part", kind: "map"},
		{path: "/list", kind: "array"},
		{path: "/list/0", diagnostic: "cannot traverse an array"},
		{path: "/zero/0", diagnostic: "cannot traverse a scalar"},
		{path: "/x", diagnostic: "nonterminal map"},
		{path: "", diagnostic: "non-root"},
		{path: "/missing", diagnostic: "does not exist"},
		{path: "/~2", diagnostic: "invalid JSON Pointer"},
	} {
		t.Run(tt.path, func(t *testing.T) {
			report, err := Explain(root, tt.path)
			if tt.diagnostic != "" {
				if err == nil || !strings.Contains(err.Error(), tt.diagnostic) {
					t.Fatalf("expected %q, got %v", tt.diagnostic, err)
				}
				return
			}
			if err != nil || report.Kind != tt.kind || report.Winner.Path != tt.path ||
				report.Winner.File != "layer.json" || len(report.History) != 1 {
				t.Fatalf("incorrect explanation for %q: %v", tt.path, err)
			}
		})
	}
}

func TestStructuralDiff(t *testing.T) {
	before := parse(t, "before.json", `{
		"a": {}, "a-": false, "nullable": null, "removed": null, "huge": 9007199254740992,
		"order":[1,2], "type":1, "nestedKind":[{"n":1}], "same":[{"z":0,"a":-0.0}],
		"equal": "unchanged", "empty": {}, "a/z": null
	}`)
	after := parse(t, "after.json", `{
		"a": {"x":1}, "a-":true, "nullable":null, "added":null, "huge":9007199254740993,
		"order":[2,1],"type":1.0, "nestedKind":[{"n":1.0}], "same":[{"a":0.0,"z":0}],
		"equal":"unchanged","empty":{},"a/z":null
	}`)
	changes := slices.Collect(Diff(before, after))
	var order []string
	for _, change := range changes {
		order = append(order, change.Change+" "+change.Path)
	}
	want := []string{
		"removed /a", "changed /a-", "added /a/x", "added /added", "changed /huge",
		"changed /nestedKind", "changed /order", "removed /removed", "changed /type",
	}
	if !slices.Equal(order, want) {
		t.Fatalf("diff order: got %q, want %q", order, want)
	}
	if c := changes[3]; c.Old != nil || c.New == nil || c.New.Kind != "null" || c.New.Value != nil {
		t.Error("absence and null were conflated")
	}
	if c := changes[4]; c.Old.Value != int64(9007199254740992) || c.New.Value != int64(9007199254740993) {
		t.Error("integer precision lost")
	}
	if c := changes[8]; c.Old.Kind != "int" || c.New.Kind != "float" {
		t.Error("numeric kinds lost")
	}
	for _, pair := range [][2]config.Value{{before, before}, {after, after}} {
		if got := slices.Collect(Diff(pair[0], pair[1])); len(got) != 0 {
			t.Fatal("tree differs from itself")
		}
	}
	seen := 0
	for range Diff(before, after) {
		seen++
		break
	}
	if seen != 1 {
		t.Error("diff did not support early termination")
	}
}

func TestEmptyRootDiff(t *testing.T) {
	a := parse(t, "a.json", "{}")
	b := parse(t, "b.json", `{"/":{},"":null}`)
	changes := slices.Collect(Diff(a, b))
	if len(changes) != 3 || changes[0].Path != "" || changes[0].Change != "removed" ||
		changes[1].Path != "/" || changes[2].Path != "/~1" {
		t.Fatal("empty root and empty key are distinct terminals")
	}
}

func TestNestedProjectionAndControlCharacters(t *testing.T) {
	root := parse(t, "cfg\r\x1b.json", `{"\u0001":[{"\u202e":"\n\u001b","z":1.0,"a":9007199254740993},[]]}`)
	report, err := Explain(root, "/\x01")
	if err != nil {
		t.Fatal(err)
	}
	text := report.Text()
	if strings.Count(text, "\n") != 3 || strings.ContainsAny(text, "\x01\x1b\r\u202e") ||
		!strings.Contains(text, `array [map {"a": int 9007199254740993, "z": float 1, "\u202e": string "\n\x1b"}, array []]`) {
		t.Fatalf("unsafe or unexpected text %q", text)
	}
	data, err := json.Marshal(report.TypedValue)
	if err != nil {
		t.Fatal(err)
	}
	const expected = `{"kind":"array","sensitive":false,"value":[{"kind":"map","sensitive":false,"value":{"a":{"kind":"int","sensitive":false,"value":9007199254740993},"z":{"kind":"float","sensitive":false,"value":1},"` + "\u202e" + `":{"kind":"string","sensitive":false,"value":"\n\u001b"}}},{"kind":"array","sensitive":false,"value":[]}]}`
	if string(data) != expected {
		t.Fatalf("unexpected nested JSON: %s", data)
	}
}

func TestReferenceMarkerDistinctFromLiteral(t *testing.T) {
	old := parse(t, "file.json", `{"x":"secret://env/REF_ONE"}`)
	v := old.Map["x"]
	v.Reference, v.Sensitive = "REF_ONE", true
	old.Map["x"] = v
	new := parse(t, "host.json", `{"x":"secret://env/REF_ONE"}`)
	changes := slices.Collect(Diff(old, new))
	if len(changes) != 1 || !changes[0].Old.Sensitive || !changes[0].New.Sensitive ||
		changes[0].Old.Value != redacted || changes[0].New.Value != redacted {
		t.Fatal("reference-to-literal change was missed or exposed")
	}
	v.Reference, v.Sensitive = "", true
	old.Map["x"] = v
	if got := slices.Collect(Diff(old, new)); len(got) != 0 {
		t.Fatal("history-only sensitivity should not affect structural equality")
	}
}
