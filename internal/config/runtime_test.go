package config

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestRuntimePreparation(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, filepath.Join(dir, "base.json"), `{"settings":{"token":"secret://env/WINNING_REF_SENTINEL","overridden":"secret://env/OLD_REF_SENTINEL","list":[{"key":42}]}}`)
	writeConfig(t, filepath.Join(dir, "override.env"), "IGNORED=present")
	writeConfig(t, filepath.Join(dir, "override.json"), `{"settings":{"overridden":"literal"}}`)
	schemaFile := filepath.Join(dir, "schema.json")
	writeConfig(t, schemaFile, `{"properties":{"settings":{"properties":{"token":{"const":""}}}}}`)
	manifest := loadTestManifest(t, dir, manifestBase+"layers=['base.json','override.env','override.json']\nschema='schema.json'")
	res, err := manifest.Resolve("base", nil)
	if err != nil {
		t.Fatal(err)
	}
	again, err := manifest.Resolve("base", nil)
	if err != nil {
		t.Fatal(err)
	}
	if result, err := Verify(res); !errors.Is(err, ErrVerificationIncomplete) || result.Status != "incomplete" {
		t.Fatalf("verify did not report incomplete validation: %v", err)
	}
	for _, tc := range []struct {
		name string
		host map[string]string
		want error
	}{
		{"missing", nil, ErrSecret},
		{"invalid UTF-8", map[string]string{"WINNING_REF_SENTINEL": "\xff"}, ErrSecret},
		{"present but fails schema", map[string]string{"WINNING_REF_SENTINEL": "VALUE_SENTINEL"}, errSchemaInvalid},
		{"present and empty", map[string]string{"WINNING_REF_SENTINEL": ""}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, err := PrepareRuntime(res, tc.host)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if err != nil {
				if root.Map != nil || strings.Contains(err.Error(), "SENTINEL") {
					t.Fatal("runtime failure exposed a guarded value")
				}
				return
			}
			settings := root.Map["settings"].Map
			token, literal := settings["token"], settings["overridden"]
			if token.Kind != String || token.String != "" || token.Reference != "" || !token.Sensitive ||
				literal.String != "literal" || !literal.Sensitive || len(literal.History()) != 1 {
				t.Fatal("runtime values or sensitivity incorrect")
			}
			settings["token"] = Value{}
			settings["list"].Array[0].Map["key"] = Value{}
		})
	}
	if !reflect.DeepEqual(res, again) || len(res.Root.Map["settings"].Map["overridden"].History()) != 2 {
		t.Fatal("runtime changed the original tree or history")
	}

	without := res
	without.Options.Schema = ""
	if result, err := Verify(without); err != nil || result.Schema != "not_configured" {
		t.Fatalf("verify without schema: %v", err)
	}

	writeConfig(t, schemaFile, `{"$ref":"outside.json"}`)
	if _, err := Verify(res); !errors.Is(err, errSchemaExternal) {
		t.Fatalf("verify failed to compile before reporting incomplete: %v", err)
	}
}

func TestVerifyValidatesStickyLiteral(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, filepath.Join(dir, "ref.env"), "X=secret://env/OLD_REF_SENTINEL")
	writeConfig(t, filepath.Join(dir, "literal.env"), "X=literal")
	writeConfig(t, filepath.Join(dir, "schema.json"), `{"properties":{"X":{"const":"literal"}}}`)
	m := loadTestManifest(t, dir, manifestBase+"layers=['ref.env','literal.env']\nschema='schema.json'")
	res, err := m.Resolve("base", nil)
	if err != nil {
		t.Fatal(err)
	}
	if result, err := Verify(res); err != nil || result.Schema != "validated" {
		t.Fatalf("verify with overridden reference: %v", err)
	}
	if _, err := PrepareRuntime(res, nil); err != nil {
		t.Fatalf("runtime requested an overridden reference: %v", err)
	}
}
