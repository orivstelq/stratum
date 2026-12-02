package main

import (
	"slices"
	"testing"
)

func TestArgumentOrder(t *testing.T) {
	for _, args := range [][]string{
		{"--manifest", "manifest.toml", "explain", "/service", "--env", "prod", "--json"},
		{"--json", "explain", "--env=prod", "--manifest=manifest.toml", "/service"},
		{"--json", "--env", "prod", "explain", "--manifest", "manifest.toml", "--", "/service"},
	} {
		got, err := parseArgs(args)
		if err != nil || got.command != "explain" || got.manifest != "manifest.toml" ||
			got.env != "prod" || !got.json || !slices.Equal(got.operands, []string{"/service"}) {
			t.Errorf("parseArgs(%q) = %+v, %v", args, got, err)
		}
	}
	got, err := parseArgs([]string{"diff", "--", "-before", "-after"})
	if err != nil || got.manifest != "./stratum.toml" || !slices.Equal(got.operands, []string{"-before", "-after"}) {
		t.Fatalf("option terminator: %+v, %v", got, err)
	}
	for _, args := range [][]string{{"-h"}, {"--help", "explain"}, {"diff", "--help"}} {
		got, err := parseArgs(args)
		if err != nil || !got.help {
			t.Errorf("help %q: %+v, %v", args, got, err)
		}
	}
}

func TestStrictArgumentHandling(t *testing.T) {
	for _, args := range [][]string{
		nil,
		{"verify"}, {"run"}, {"unknown"},
		{"explain", "/x"}, {"explain", "--env", "prod"}, {"explain", "/x", "/y", "--env", "prod"},
		{"explain", "/x", "--env="}, {"explain", "/x", "--env", "--json"},
		{"diff", "base"}, {"diff", "base", "prod", "extra"}, {"diff", "base", "prod", "--env", "prod"},
		{"diff", "base", "prod", "--json=true"}, {"diff", "base", "prod", "--json", "--json"},
		{"diff", "base", "prod", "--manifest="}, {"diff", "base", "prod", "--manifest", "--json"},
		{"diff", "base", "prod", "--manifest", "one", "--manifest=two"},
		{"diff", "base", "prod", "-json"}, {"--help", "--json"}, {"explain", "--help", "/x"},
	} {
		if _, err := parseArgs(args); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
}

func TestRunArgumentBoundary(t *testing.T) {
	child := []string{"-tool", "--json", "--manifest", "child", "--", "", "a\nb", "with spaces"}
	args := append([]string{"--manifest=app.toml", "run", "--env=prod", "--"}, child...)
	got, err := parseArgs(args)
	if err != nil || got.command != "run" || got.env != "prod" || got.json ||
		got.manifest != "app.toml" || !slices.Equal(got.child, child) {
		t.Fatalf("run arguments changed: %+v, %v", got, err)
	}
	for _, args := range [][]string{
		{"run", "--env", "prod", "tool"},
		{"run", "--env", "prod", "--"},
		{"run", "--env", "prod", "--", ""},
		{"run", "--", "tool"},
		{"run", "extra", "--env", "prod", "--", "tool"},
		{"run", "--json", "--env", "prod", "--", "tool"},
		{"--json", "run", "--env", "prod", "--", "tool"},
		{"run", "--help", "--", "tool"},
	} {
		if _, err := parseArgs(args); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
}
