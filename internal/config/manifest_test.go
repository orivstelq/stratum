package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDecodePointer(t *testing.T) {
	for _, tt := range []struct {
		pointer string
		keys    []string
	}{
		{"", nil},
		{"/", []string{""}},
		{"/café/~0/~1//~01/~10", []string{"café", "~", "/", "", "~1", "/0"}},
		{"/%2F/a.b/01/-", []string{"%2F", "a.b", "01", "-"}},
	} {
		got, err := DecodePointer(tt.pointer)
		if err != nil || !reflect.DeepEqual(got, tt.keys) {
			t.Errorf("DecodePointer(%q) = %q, %v", tt.pointer, got, err)
		}
	}
	for _, pointer := range []string{"no-slash", "#/fragment", "/x~", "/~2", "/~é", "/\xff"} {
		if _, err := DecodePointer(pointer); !errors.Is(err, errPointer) {
			t.Errorf("DecodePointer(%q) = %v", pointer, err)
		}
	}
}

func TestManifestValidation(t *testing.T) {
	for _, tt := range []struct {
		name, data, diagnostic string
	}{
		{"missing version", "[environments.base]", "version"},
		{"unknown root field", "version=1\nCONFIDENTIAL_INPUT_SENTINEL=true\n[environments.base]", "unknown root field"},
		{"bad version", "version=2\n[environments.base]", "version"},
		{"float version", "version=1.0\n[environments.base]", "version"},
		{"empty", "version=1\n[environments]", "at least one"},
		{"wrong environment type", "version=1\n[environments]\nbase=[]", "environment must be a map"},
		{"wrong environment name", "version=1\n[environments.'a b']", "invalid environment name"},
		{"unknown environment field", manifestBase + "CONFIDENTIAL_INPUT_SENTINEL=true", "unknown environment field"},
		{"wrong imports type", manifestBase + "imports='base'", "imports"},
		{"bad imported name", manifestBase + "imports=['a/b']", "invalid imported"},
		{"missing import", manifestBase + "imports=['CONFIDENTIAL_INPUT_SENTINEL']", "defined environment"},
		{"wrong layers type", manifestBase + "layers=[1]", "layers"},
		{"remote layer", manifestBase + "layers=['https://example.test/a.toml']", "local file"},
		{"unknown extension", manifestBase + "layers=['config.txt']", "supported layer extension"},
		{"bad schema", manifestBase + "schema=false", "schema"},
		{"empty schema", manifestBase + "schema=''", "schema"},
		{"invalid inherit", manifestBase + "inherit=['A-B']", "inherit"},
		{"wrong host type", manifestBase + "host=[]", "host"},
		{"invalid host pointer", manifestBase + "host={ '/x~2'='VAR' }", "invalid JSON Pointer"},
		{"invalid host name", manifestBase + "host={ '/x'='3VAR' }", "invalid host variable"},
		{"root host", manifestBase + "host={ ''='VAR' }", "non-root"},
		{"overlap", manifestBase + "host={ '/a~1b/z'='SECOND', '/a~1b'='FIRST' }", "overlapping"},
		{"overlap empty component", manifestBase + "host={ '//x'='SECOND', '/'='FIRST' }", "overlapping"},
		{"invalid export", manifestBase + "exports={ 'A-B'='/x' }", "export name"},
		{"invalid export pointer", manifestBase + "exports={ A='x' }", "invalid JSON Pointer"},
		{"empty export pointer", manifestBase + "exports={ A='' }", "non-root"},
		{"duplicate export", manifestBase + "exports={ A='/x', 'A'='/y' }", "invalid syntax"},
		{"duplicate table", manifestBase + "[environments.base]", "invalid syntax"},
		{"invalid UTF-8", manifestBase + "#\xff", "UTF-8"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "stratum.toml")
			writeConfig(t, file, tt.data)
			_, err := LoadManifest(file)
			if err == nil || !strings.Contains(err.Error(), tt.diagnostic) || strings.Contains(err.Error(), confidential) {
				t.Fatalf("LoadManifest returned %v", err)
			}
		})
	}
}

const manifestBase = "version=1\n[environments.base]\n"

func writeConfig(t *testing.T, path, input string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(input), 0o600); err != nil {
		t.Fatal(err)
	}
}

func loadTestManifest(t *testing.T, dir, data string) *Manifest {
	t.Helper()
	path := filepath.Join(dir, "stratum.toml")
	writeConfig(t, path, data)
	m, err := LoadManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	return m
}
