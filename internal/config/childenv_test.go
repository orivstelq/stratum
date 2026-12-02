package config

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestChildEnvironment(t *testing.T) {
	root, err := Parse("layer.json", []byte(`{"nest":{"a/~":" x=y\n"},"true":true,"false":false,"int":-9223372036854775808,"float":5e-324,"zero":-0.0,"literal":"secret://env/ORDINARY"}`))
	if err != nil {
		t.Fatal(err)
	}
	snapshot := map[string]string{"PATH": "/bin", "AMBIENT": "hidden", "STR": "inherited\x00", "EMPTY": ""}
	opts := EnvironmentOptions{
		Inherit: []string{"PATH", "STR", "ABSENT", "EMPTY", "PATH"},
		Exports: map[string]string{
			"STR": "/nest/a~1~0", "INT": "/int", "YES": "/true", "NO": "/false",
			"FLOAT": "/float", "ZERO": "/zero", "LITERAL": "/literal",
		},
	}
	got, err := ChildEnvironment(root, opts, snapshot)
	want := []string{"EMPTY=", "FLOAT=5e-324", "INT=-9223372036854775808", "LITERAL=secret://env/ORDINARY",
		"NO=false", "PATH=/bin", "STR= x=y\n", "YES=true", "ZERO=-0"}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("incorrect environment: %v (%d entries)", err, len(got))
	}
	if v, err := strconv.ParseFloat(strings.TrimPrefix(got[1], "FLOAT="), 64); err != nil || v != math.SmallestNonzeroFloat64 {
		t.Fatal("float export lost precision")
	}
	empty, err := ChildEnvironment(root, EnvironmentOptions{}, snapshot)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty environment must be explicit: %v", err)
	}
}

func TestChildEnvironmentRejectsInvalidExports(t *testing.T) {
	root, err := Parse("layer.json", []byte(`{"null":null,"map":{},"array":[1],"str":"ok","nul":"UNSAFE_VALUE\u0000"}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		opts EnvironmentOptions
		want string
	}{
		{"missing", EnvironmentOptions{Exports: map[string]string{"VAR": "/missing"}}, "does not exist"},
		{"non-map parent", EnvironmentOptions{Exports: map[string]string{"VAR": "/str/x"}}, "non-map"},
		{"array indexing", EnvironmentOptions{Exports: map[string]string{"VAR": "/array/0"}}, "non-map"},
		{"null", EnvironmentOptions{Exports: map[string]string{"VAR": "/null"}}, "requires a string"},
		{"empty map", EnvironmentOptions{Exports: map[string]string{"VAR": "/map"}}, "requires a string"},
		{"array", EnvironmentOptions{Exports: map[string]string{"VAR": "/array"}}, "requires a string"},
		{"root", EnvironmentOptions{Exports: map[string]string{"VAR": ""}}, "invalid export pointer"},
		{"bad pointer", EnvironmentOptions{Exports: map[string]string{"VAR": "/~2"}}, "invalid export pointer"},
		{"bad export name", EnvironmentOptions{Exports: map[string]string{"BAD=VAR": "/str"}}, "invalid export name"},
		{"bad inherited name", EnvironmentOptions{Inherit: []string{"-BAD"}}, "invalid inherited"},
		{"NUL export", EnvironmentOptions{Exports: map[string]string{"VAR": "/nul"}}, "contains NUL"},
		{"NUL inherited", EnvironmentOptions{Inherit: []string{"BAD"}}, "contains NUL"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ChildEnvironment(root, tc.opts, map[string]string{"BAD": "UNSAFE_VALUE\x00"})
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "UNSAFE_VALUE") {
				t.Fatalf("invalid or unsafe diagnostic: %v", err)
			}
		})
	}
}
