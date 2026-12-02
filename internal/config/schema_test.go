package config

import (
	"errors"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestSchemaValidation(t *testing.T) {
	for _, tc := range []struct {
		name, doc, instance string
		invalid             bool
	}{
		{"nested constraints", `{"type":"object","properties":{"items":{"type":"array","items":{"type":"object","required":["name"],"properties":{"name":{"type":"string","minLength":2}}}}},"required":["items"]}`, `{"items":[{"name":"ok"}]}`, false},
		{"nested constraint failure", `{"properties":{"items":{"items":{"properties":{"name":{"minLength":2}}}}}}`, `{"items":[{"name":"x"}]}`, true},
		{"exact int64 maximum", `{"properties":{"x":{"const":9223372036854775807}}}`, `{"x":9223372036854775807}`, false},
		{"adjacent large integer", `{"properties":{"x":{"minimum":9223372036854775807}}}`, `{"x":9223372036854775806}`, true},
		{"integral float is integer", `{"properties":{"x":{"type":"integer","const":9007199254740996}}}`, `{"x":9007199254740996.0}`, false},
		{"fractional float is not integer", `{"properties":{"x":{"type":"integer"}}}`, `{"x":1.5}`, true},
		{"numeric kinds equal in uniqueItems", `{"properties":{"x":{"uniqueItems":true}}}`, `{"x":[1,1.0]}`, true},
		{"signed zero is equal", `{"properties":{"x":{"uniqueItems":true}}}`, `{"x":[-0.0,0]}`, true},
		{"decimal multiple", `{"properties":{"x":{"multipleOf":0.1}}}`, `{"x":0.3}`, false},
		{"no string conversion", `{"properties":{"x":{"type":"integer"}}}`, `{"x":"1"}`, true},
		{"no default insertion", `{"required":["x"],"properties":{"x":{"default":1}}}`, `{}`, true},
		{"boolean schema", `false`, `{}`, true},
		{"local pointer", `{"$defs":{"value":{"type":"integer"}},"properties":{"x":{"$ref":"#/$defs/value"}}}`, `{"x":1}`, false},
		{"percent-escaped pointer", `{"$defs":{"a b":{"type":"integer"}},"properties":{"x":{"$ref":"#/$defs/a%20b"}}}`, `{"x":1}`, false},
		{"local anchor", `{"$defs":{"positive":{"$anchor":"positive","exclusiveMinimum":0}},"properties":{"x":{"$ref":"#positive"}}}`, `{"x":0}`, true},
		{"embedded resource", `{"$id":"https://example.test/root","$defs":{"value":{"$id":"child","$defs":{"n":{"minimum":1}},"$ref":"#/$defs/n"}},"properties":{"x":{"$ref":"child"}}}`, `{"x":0}`, true},
		{"root URI alias", `{"$id":"https://example.test/root","$defs":{"n":{"const":5}},"properties":{"x":{"$ref":"https://example.test/root#/$defs/n"}}}`, `{"x":5}`, false},
		{"literal ref keyword", `{"const":{"$ref":"https://example.test/value"}}`, `{"$ref":"https://example.test/value"}`, false},
		{"draft 4", `{"$schema":"http://json-schema.org/draft-04/schema#","properties":{"x":{"minimum":1,"exclusiveMinimum":true}}}`, `{"x":1}`, true},
		{"draft 6", `{"$schema":"http://json-schema.org/draft-06/schema#","properties":{"x":{"const":2}}}`, `{"x":1}`, true},
		{"draft 7 format assertion", `{"$schema":"http://json-schema.org/draft-07/schema#","properties":{"x":{"format":"email"}}}`, `{"x":"invalid"}`, true},
		{"draft 2019 recursive reference", `{"$schema":"https://json-schema.org/draft/2019-09/schema","$recursiveAnchor":true,"required":["x"],"properties":{"child":{"$recursiveRef":"#"}}}`, `{"x":0,"child":{}}`, true},
		{"draft 2020 format annotation", `{"$schema":"https://json-schema.org/draft/2020-12/schema","properties":{"x":{"format":"email"}}}`, `{"x":"invalid"}`, false},
		{"draft 2020 dynamic reference", `{"$dynamicAnchor":"node","required":["x"],"properties":{"child":{"$dynamicRef":"#node"}}}`, `{"x":1,"child":{"x":2}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "schema.json")
			writeConfig(t, file, tc.doc)
			schema, err := loadSchema(file, 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			root, err := Parse("instance.json", []byte(tc.instance))
			if err != nil {
				t.Fatal(err)
			}
			err = validateSchema(schema, root)
			if tc.invalid != errors.Is(err, errSchemaInvalid) || !tc.invalid && err != nil {
				t.Fatalf("invalid=%t, error=%v", tc.invalid, err)
			}
		})
	}
}

func TestSchemaRejectsUnsafeInputs(t *testing.T) {
	dir := t.TempDir()
	external := filepath.Join(dir, "outside.json")
	writeConfig(t, external, "true")
	file := filepath.Join(dir, "schema.json")
	for _, tc := range []struct {
		name, doc string
		want      error
	}{
		{"nested duplicate", `{"properties":{"x":{"type":"string","\u0074ype":"number"}}}`, errDuplicate},
		{"bad root", "[]", errSchemaSyntax},
		{"trailing document", "{} false", errSyntax},
		{"unpaired surrogate", `{"title":"\ud800"}`, errSyntax},
		{"invalid value type", `{"type":"SCHEMA_CONTENT_SENTINEL"}`, errSchemaSyntax},
		{"invalid regexp", `{"pattern":"[SCHEMA_CONTENT_SENTINEL"}`, errSchemaSyntax},
		{"large exponent", `{"minimum":1e9999999999999999}`, errSchemaNumber},
		{"large cardinality", `{"maxItems":9223372036854775808}`, errSchemaNumber},
		{"absent local target", `{"$ref":"#/$defs/absent"}`, errSchemaSyntax},
		{"external relative", `{"$ref":"outside.json"}`, errSchemaExternal},
		{"external absolute", `{"$ref":"file://` + external + `"}`, errSchemaExternal},
		{"external HTTP", `{"$ref":"https://example.test/SCHEMA_CONTENT_SENTINEL"}`, errSchemaExternal},
		{"external modern builtin ref", `{"$ref":"https://json-schema.org/draft/2020-12/schema"}`, errSchemaExternal},
		{"external draft-4 builtin ref", `{"$schema":"http://json-schema.org/draft-04/schema#","$ref":"http://json-schema.org/draft-04/schema#"}`, errSchemaExternal},
		{"external relative builtin ref", `{"$id":"https://json-schema.org/draft/2020-12/example","$ref":"schema"}`, errSchemaExternal},
		{"unused external ref", `{"$defs":{"unused":{"$ref":"outside.json"}}}`, errSchemaExternal},
		{"external ref reached through annotation", `{"$ref":"#/examples/0","examples":[{"$ref":"https://json-schema.org/draft/2020-12/schema"}]}`, errSchemaExternal},
		{"external ref through embedded resource", `{"$ref":"child#/examples/0","$defs":{"x":{"$id":"child","examples":[{"$ref":"https://json-schema.org/draft/2020-12/schema"}]}}}`, errSchemaExternal},
		{"external custom metaschema", `{"$schema":"https://example.test/SCHEMA_CONTENT_SENTINEL"}`, errSchemaExternal},
		{"external dynamic reference", `{"$dynamicRef":"https://example.test/schema#n"}`, errSchemaExternal},
		{"external recursive reference", `{"$schema":"https://json-schema.org/draft/2019-09/schema","$recursiveRef":"https://example.test/schema#"}`, errSchemaExternal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeConfig(t, file, tc.doc)
			_, err := loadSchema(file, 0, 0)
			if !errors.Is(err, tc.want) || strings.Contains(err.Error(), "SCHEMA_CONTENT_SENTINEL") {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestSchemaInputLimits(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "schema.json")
	for _, tc := range []struct {
		name, doc    string
		bytes, nodes int
		diagnostic   string
	}{
		{"invalid UTF-8", "\xff", 0, 0, "not valid UTF-8"},
		{"byte limit", "{}" + strings.Repeat(" ", MaxInputBytes-1), 0, 0, "4 MiB"},
		{"depth limit", `{"examples":` + strings.Repeat("[", MaxDepth-1) + "0" + strings.Repeat("]", MaxDepth-1) + "}", 0, 0, "nesting"},
		{"cumulative bytes", "{}", MaxResolutionBytes - 1, 0, "64 MiB"},
		{"cumulative nodes", `{"const":0}`, 0, MaxNodes - 1, "100000"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeConfig(t, file, tc.doc)
			if _, err := loadSchema(file, tc.bytes, tc.nodes); err == nil || !strings.Contains(err.Error(), tc.diagnostic) {
				t.Fatalf("got %v", err)
			}
		})
	}
	fifo := filepath.Join(dir, "schema.fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{dir, fifo} {
		if _, err := loadSchema(path, 0, 0); err == nil || !strings.Contains(err.Error(), "regular file") {
			t.Fatalf("accepted nonregular schema: %v", err)
		}
	}
}

func TestValidationDiagnosticsAreStructuralAndDeterministic(t *testing.T) {
	file := filepath.Join(t.TempDir(), "schema.json")
	writeConfig(t, file, `{"additionalProperties":{"const":"SCHEMA_SECRET_SENTINEL"}}`)
	schema, err := loadSchema(file, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	root, err := Parse("instance.json", []byte(`{"z":"VALUE_SENTINEL","a~/\n":"VALUE_SENTINEL"}`))
	if err != nil {
		t.Fatal(err)
	}
	for range 20 {
		err := validateSchema(schema, root)
		if err == nil || err.Error() != `configuration does not satisfy schema at JSON Pointer "/a~0~1\n"` {
			t.Fatalf("unexpected validation diagnostic: %q", err)
		}
	}
}
