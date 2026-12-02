package config

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

func TestServiceFixtures(t *testing.T) {
	for _, ext := range []string{"toml", "yaml", "json"} {
		t.Run(ext, func(t *testing.T) {
			file := "testdata/service." + ext
			root, err := Load(file)
			if err != nil {
				t.Fatal(err)
			}
			if root.Kind != Map || root.Source.Pointer() != "" {
				t.Fatal("invalid root")
			}
			service := root.Map["service"].Map
			if v := service["name"]; v.Kind != String || v.String != "café-api" {
				t.Error("invalid service name")
			}
			if v := service["request_id"]; v.Kind != Int || v.Int != 9007199254740993 {
				t.Error("integer lost precision")
			}
			if v := service["timeout"]; v.Kind != Float || v.Float != 2 {
				t.Error("float kind or value lost")
			}
			if v := service["enabled"]; v.Kind != Bool || !v.Bool {
				t.Error("invalid boolean")
			}
			if v := service["token"]; v.Kind != String || v.String != "secret://env/SERVICE_TOKEN" ||
				v.Source.File != file || v.Source.Kind != FileSource || v.Source.Pointer() != "/service/token" {
				t.Error("invalid reference value or source")
			}
			if v := service["endpoints"]; v.Kind != Array || len(v.Array) != 1 ||
				v.Array[0].Map["weights"].Array[1].Float != 0.5 ||
				v.Array[0].Map["url"].Source.Pointer() != "/service/endpoints" {
				t.Error("invalid array value or source")
			}
			if ext != "toml" && service["fallback"].Kind != Null {
				t.Error("invalid null")
			}
			if ext == "yaml" && service["description"].String != "Customer-facing API\nProduction traffic" {
				t.Error("invalid block string")
			}
			pos := service["token"].Source
			want := map[string][2]int{"toml": {0, 0}, "yaml": {6, 10}, "json": {7, 14}}[ext]
			if [2]int{pos.Line, pos.Column} != want {
				t.Errorf("token position = %d:%d, want %v", pos.Line, pos.Column, want)
			}
		})
	}

	root, err := Load("testdata/runtime.env")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"SERVICE_NAME": "café-api", "SERVICE_ENABLED": "true", "SERVICE_TOKEN": "secret://env/SERVICE_TOKEN",
		"SERVICE_BANNER": "  # Café API  ", "SERVICE_LOG": "info # kept literally",
		"SERVICE_TEMPLATE": "${UNEXPANDED}", "SERVICE_EMPTY": "",
	}
	if len(root.Map) != len(want) {
		t.Fatal("unexpected number of dotenv entries")
	}
	for key, value := range want {
		if v := root.Map[key]; v.Kind != String || v.String != value || v.Source.Pointer() != "/"+key {
			t.Errorf("invalid dotenv entry for %s", key)
		}
	}
	if pos := root.Map["SERVICE_NAME"].Source; pos.Line != 2 || pos.Column != 1 {
		t.Errorf("dotenv position = %d:%d", pos.Line, pos.Column)
	}
}

func TestWalkTerminals(t *testing.T) {
	root, err := Parse("input.json", []byte(`{"a":{"z":1,"":{},"x/y~":[{"ignored":0}]},"a-":5,"a0":6,"":7,"/":8,"~":9,".":0}`))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"/", "/.", "/a-", "/a/", "/a/x~1y~0", "/a/z", "/a0", "/~0", "/~1"}
	for range 10 {
		var got []string
		root.WalkTerminals(func(v Value) { got = append(got, v.Source.Pointer()) })
		if !slices.Equal(got, want) {
			t.Fatalf("traversal = %q, want %q", got, want)
		}
	}
}

func TestRejectInputs(t *testing.T) {
	for _, tc := range []struct {
		name, ext, input string
	}{
		{"mixed delimiters", "json", `{"x":[}}`},
		{"missing comma", "json", `{"x":[1 2]}`},
		{"trailing comma", "json", `{"x":[1,]}`},
		{"trailing object comma", "json", `{"x":1,}`},
		{"second document", "json", `{} {}`},
		{"nonmap root", "json", `[1]`},
		{"nested duplicate", "json", `{"x":[{"token":1,"\u0074oken":2}]}`},
		{"high surrogate", "json", `{"x":"\ud800"}`},
		{"low surrogate key", "json", `{"\udfff":1}`},
		{"unpaired sequence", "json", `{"x":"\ud800\u0041"}`},
		{"second document", "yaml", "x: 1\n---\ny: 2"},
		{"nonmap root", "yaml", "- a"},
		{"nested duplicate", "yaml", "x: [{token: 1, 'token': 2}]"},
		{"anchor", "yaml", "x: &ref 1"},
		{"alias", "yaml", "x: *ref"},
		{"merge", "yaml", "x: {<<: {a: 1}}"},
		{"explicit tag", "yaml", "x: !!str hello"},
		{"explicit collection tag", "yaml", "!!map {x: 1}"},
		{"standalone tag", "yaml", "x: ! hello"},
		{"standalone map tag", "yaml", "!\nx: hello"},
		{"standalone key tag", "yaml", "{! x: hello}"},
		{"unicode before standalone tag", "yaml", "{café: ! hello}"},
		{"directive", "yaml", "%YAML 1.1\n---\nx: 1"},
		{"standalone tag after BOM", "yaml", "\uFEFFé: ! literal"},
		{"directive after BOM", "yaml", "\uFEFF%TAG !e! tag:example.test,2026:\n---\nx: 1"},
		{"trailing directive", "yaml", "x: 1\n...\n%YAML 1.1\n"},
		{"directive after YAML line break", "yaml", "#comment\u0085%YAML 1.1\n---\nx: 1"},
		{"non-string key", "yaml", "true: 1"},
		{"complex key", "yaml", "? [x, y]\n: 1"},
		{"implicit empty", "yaml", "x:"},
		{"implicit timestamp", "yaml", "x: 2025-10-23"},
		{"capitalized boolean", "yaml", "x: True"},
		{"capitalized null", "yaml", "x: NULL"},
		{"nonfinite", "yaml", "x: .nan"},
		{"hexadecimal", "yaml", "x: 0x10"},
		{"overflowing hexadecimal", "yaml", "x: 0x1000000000000000000000"},
		{"octal", "yaml", "x: 012"},
		{"leading plus", "yaml", "x: +12"},
		{"leading dot", "yaml", "x: .12"},
		{"trailing dot", "yaml", "x: 12."},
		{"surrogate escape", "yaml", "x: \"\\uD800\""},
		{"nested duplicate", "toml", "x = [{token = 1, 'token' = 2}]"},
		{"dotted duplicate", "toml", "a.b = 1\na.b = 2"},
		{"table redefinition", "toml", "[a]\nb=1\n[a]\nc=2"},
		{"inline table extension", "toml", "a={b=1}\na.c=2"},
		{"malformed", "toml", "a=['broken"},
		{"timestamp", "toml", "x = 2025-10-23T18:00:00Z"},
		{"local datetime", "toml", "x = 2025-10-23 18:00:00"},
		{"local date", "toml", "x = 2025-10-23"},
		{"local time", "toml", "x = 18:00:00"},
		{"nonfinite", "toml", "x = [+inf]"},
		{"surrogate escape", "toml", "x = \"\\uD800\""},
		{"duplicate", "env", "TOKEN=one\nTOKEN=two"},
		{"export", "env", "export TOKEN=one"},
		{"bad name", "env", "TOKEN-X=one"},
		{"bare CR", "env", "X=one\r"},
		{"inline comment", "env", "X='one' # trailing"},
		{"unclosed quote", "env", "X=\"one"},
		{"multiline", "env", "X='one\ntwo'"},
		{"quote escaping", "env", "X='one\\'two'"},
	} {
		t.Run(tc.ext+"/"+tc.name, func(t *testing.T) {
			if _, err := Parse("input."+tc.ext, []byte(tc.input)); err == nil {
				t.Fatal("accepted invalid input")
			}
		})
	}
}

func TestAcceptedStringsAndPositions(t *testing.T) {
	for _, tc := range []struct {
		ext, input, want string
		line, column     int
	}{
		{"json", `{"é":"\ud83d\ude00"}`, "😀", 1, 6},
		{"json", `{"é":"\\ud800"}`, `\ud800`, 1, 6},
		{"json", `{"é":"\ufffd"}`, "�", 1, 6},
		{"yaml", "{é: 'True'}", "True", 1, 5},
		{"yaml", "\uFEFFé: literal\n", "literal", 1, 4},
		{"yaml", "é: \"first\n%second\"\n", "first %second", 1, 4},
		{"yaml", "é: 2025 plans\n", "2025 plans", 1, 4},
		{"yaml", "é: 'secret://invalid'\n", "secret://invalid", 1, 4},
		{"yaml", "é: |-\n  %YAML 1.1\n  !keep\n", "%YAML 1.1\n!keep", 1, 4},
		{"toml", "\"é\" = 'secret://invalid'", "secret://invalid", 0, 0},
		{"env", "# comment\r\n \tKEY = 'a\\b'  \r\n", `a\b`, 2, 3},
	} {
		t.Run(tc.ext+"/"+tc.input, func(t *testing.T) {
			root, err := Parse("input."+tc.ext, []byte(tc.input))
			if err != nil {
				t.Fatal(err)
			}
			key := "é"
			if tc.ext == "env" {
				key = "KEY"
			}
			v := root.Map[key]
			if v.Kind != String || v.String != tc.want || v.Source.Line != tc.line || v.Source.Column != tc.column {
				t.Errorf("unexpected string or position: %q at %d:%d", v.String, v.Source.Line, v.Source.Column)
			}
		})
	}
}

func TestNumberBoundaries(t *testing.T) {
	for _, ext := range []string{"json", "yaml", "toml"} {
		t.Run(ext, func(t *testing.T) {
			for _, tc := range []struct {
				literal    string
				kind       Kind
				intValue   int64
				floatValue float64
			}{
				{"9223372036854775807", Int, math.MaxInt64, 0},
				{"-9223372036854775808", Int, math.MinInt64, 0},
				{"-0", Int, 0, 0},
				{"-0.0", Float, 0, math.Copysign(0, -1)},
				{"0e-9999", Float, 0, 0},
				{"1.7976931348623157e308", Float, 0, math.MaxFloat64},
				{"4.9406564584124654e-324", Float, 0, math.SmallestNonzeroFloat64},
				{"9223372036854775808", Null, 0, 0},
				{"-9223372036854775809", Null, 0, 0},
				{"1e999", Null, 0, 0},
				{"-1e-999", Null, 0, 0},
				{"2e-324", Null, 0, 0},
			} {
				var text string
				switch ext {
				case "json":
					text = `{"x":` + tc.literal + "}"
				case "yaml":
					text = "x: " + tc.literal
				case "toml":
					text = "x = " + tc.literal
				}
				root, err := Parse("input."+ext, []byte(text))
				if tc.kind == Null {
					if err == nil {
						t.Errorf("accepted %s", tc.literal)
					}
					continue
				}
				if err != nil {
					t.Errorf("%s: %v", tc.literal, err)
					continue
				}
				v := root.Map["x"]
				if v.Kind != tc.kind || v.Int != tc.intValue || math.Float64bits(v.Float) != math.Float64bits(tc.floatValue) {
					t.Errorf("wrong value or kind for %s: %+v", tc.literal, v)
				}
			}
		})
	}
	root, err := Parse("base.toml", []byte("hex=0x7fff_ffff_ffff_ffff\nlow=1_0e-999"))
	if err == nil {
		t.Fatal("accepted underflow with underscores", root.Kind)
	}
	root, err = Parse("base.toml", []byte("hex=0x7fff_ffff_ffff_ffff\nbin=0b101"))
	if err != nil || root.Map["hex"].Int != math.MaxInt64 || root.Map["bin"].Int != 5 {
		t.Fatalf("TOML base integers: %v", err)
	}
}

func TestResourceLimits(t *testing.T) {
	for _, ext := range []string{"json", "yaml", "toml", "env"} {
		t.Run(ext, func(t *testing.T) {
			file := "input." + ext
			var input string
			switch ext {
			case "json", "yaml":
				input = "{}"
			}
			if _, err := Parse(file, []byte(input+strings.Repeat(" ", MaxInputBytes-len(input)))); err != nil {
				t.Fatalf("exact byte limit: %v", err)
			}
			if _, err := Parse(file, []byte(strings.Repeat(" ", MaxInputBytes+1))); err == nil || !strings.Contains(err.Error(), "4 MiB") {
				t.Fatalf("byte limit: %v", err)
			}
			if _, err := Parse(file, []byte{0xff, 0xfe}); err == nil || !strings.Contains(err.Error(), "UTF-8") {
				t.Fatalf("UTF-8 check: %v", err)
			}
			if ext != "env" {
				for _, levels := range []int{MaxDepth - 2, MaxDepth - 1} {
					arrays := strings.Repeat("[", levels) + "0" + strings.Repeat("]", levels)
					source := collectionInput(ext, arrays)
					_, err := Parse(file, []byte(source))
					if levels == MaxDepth-2 && err != nil || levels == MaxDepth-1 && !errors.Is(err, errDepth) {
						t.Fatalf("depth %d: %v", levels+2, err)
					}
				}
			}
			for _, nodes := range []int{MaxNodes, MaxNodes + 1} {
				var source string
				if ext == "env" {
					var b strings.Builder
					for i := range nodes - 1 {
						b.WriteString("X" + strconv.Itoa(i) + "=\n")
					}
					source = b.String()
				} else {
					source = collectionInput(ext, "["+strings.Repeat("0,", nodes-3)+"0]")
				}
				_, err := Parse(file, []byte(source))
				if nodes == MaxNodes && err != nil || nodes > MaxNodes && !errors.Is(err, errNodes) {
					t.Fatalf("node count %d: %v", nodes, err)
				}
			}
		})
	}
	dotted := strings.Repeat("a.", MaxDepth-1) + "x = 1"
	if _, err := Parse("input.toml", []byte(dotted)); !errors.Is(err, errDepth) {
		t.Fatalf("TOML dotted depth: %v", err)
	}
}

func collectionInput(ext, array string) string {
	switch ext {
	case "json":
		return `{"x":` + array + "}"
	case "yaml":
		return "x: " + array
	default:
		return "x = " + array
	}
}

func TestLoadRegularFiles(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, ".env")
	if err := os.WriteFile(file, []byte("NAME=value"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.env")
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{file, link} {
		root, err := Load(path)
		if err != nil || root.Map["NAME"].Source.File != path {
			t.Fatalf("layer filename: %v", err)
		}
	}
	fifo := filepath.Join(dir, "pipe.env")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{fifo, dir, filepath.Join(dir, "missing.env")} {
		if _, err := Load(path); err == nil {
			t.Fatalf("accepted %s", path)
		}
	}
	if _, err := Parse("input.txt", []byte("{}")); err == nil {
		t.Fatal("accepted an unknown extension")
	}
}

const confidential = "CONFIDENTIAL_INPUT_SENTINEL"

func TestDiagnosticConfidentiality(t *testing.T) {
	for _, tc := range []struct{ ext, input string }{
		{"json", `{"%s":{"secret":"%s","secret":]}}`},
		{"yaml", "x: !%s %s"},
		{"yaml", "%s: { nested: 1, nested: %s }"},
		{"toml", "[%s]\nx=1\n[%s]\nx=2"},
		{"toml", "x = [\"%s\", %s"},
		{"env", "%s='%s"},
	} {
		t.Run(tc.ext, func(t *testing.T) {
			_, err := Parse("private."+tc.ext, []byte(fmt.Sprintf(tc.input, confidential, confidential)))
			if err == nil || !strings.Contains(err.Error(), "private."+tc.ext) {
				t.Fatalf("missing safe context: %v", err)
			}
			for cause := err; cause != nil; cause = errors.Unwrap(cause) {
				if strings.Contains(cause.Error(), confidential) || strings.Contains(fmt.Sprintf("%+v", cause), confidential) {
					t.Fatal("diagnostic exposed input")
				}
			}
		})
	}
}

func FuzzJSON(f *testing.F) {
	fuzzLayer(f, "json", `{"a":[{"x":1,"\u0078":2}]}`, `{"x":"\ud800"}`, `{"x":9223372036854775808}`, `{"x":"é"}`)
}

func FuzzYAML(f *testing.F) {
	fuzzLayer(f, "yaml", "x: ! literal", "x: [{a: 1, a: 2}]", "x: &ref [*ref]", "x: 1e999", "x: café")
}

func FuzzTOML(f *testing.F) {
	fuzzLayer(f, "toml", "x = [{a = 1, a = 2}]", "x = 1e-999", "x = 0x8000_0000_0000_0000", "x = 'café'")
}

func FuzzDotenv(f *testing.F) {
	fuzzLayer(f, "env", "X='unterminated", "X=é\r\nX=y", "X='secret://env/X'", "X=${HOME}")
}

func fuzzLayer(f *testing.F, ext string, seeds ...string) {
	for _, seed := range seeds {
		f.Add([]byte(seed))
	}
	f.Add([]byte{0xff})
	f.Fuzz(func(t *testing.T, data []byte) {
		file := "fuzz." + ext
		first, err := Parse(file, data)
		second, again := Parse(file, data)
		if err != nil {
			if again == nil || again.Error() != err.Error() {
				t.Fatal("nondeterministic rejection")
			}
			if strings.Contains(err.Error(), confidential) {
				t.Fatal("diagnostic exposed input")
			}
			return
		}
		if again != nil || first.Kind != Map || !reflect.DeepEqual(first, second) {
			t.Fatal("nondeterministic tree or invalid root")
		}
		var pointers []string
		first.WalkTerminals(func(v Value) {
			if v.Source.File != file || v.Source.Kind != FileSource {
				t.Fatal("missing source")
			}
			pointers = append(pointers, v.Source.Pointer())
		})
		if !slices.IsSorted(pointers) || len(slices.Compact(pointers)) != len(pointers) {
			t.Fatal("invalid traversal")
		}
	})
}
