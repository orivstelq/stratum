package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestExecutableInspection(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "stratum")
	goTool := filepath.Join(runtime.GOROOT(), "bin", "go")
	if output, err := exec.Command(goTool, "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build executable: %v\n%s", err, output)
	}
	write := func(file, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("stratum.toml", `version=1
[environments.old]
layers=["old.json"]
[environments.new]
imports=["old"]
layers=["new.json"]
[environments.new.host]
"/host"="STRATUM_TEST_HOST"
[environments.plain]
layers=["plain.json"]
[environments.invalid]
layers=["invalid.json"]
[environments.valid_schema]
layers=["valid.json"]
schema="validation.json"
[environments.invalid_schema]
layers=["bad-schema-instance.json"]
schema="validation.json"
[environments.pending_schema]
layers=["pending.json"]
schema="validation.json"
[environments.bad_schema]
layers=["pending.json"]
schema="malformed-schema.json"
`)
	write("old.json", `{"a/b~":null,"empty":{},"list":[1.0,{"k":9223372036854775807}],"ref":"secret://env/OLD_REFERENCE_SENTINEL","taint":"secret://env/HISTORY_REFERENCE_SENTINEL"}`)
	write("new.json", `{"list":[1,{"k":9223372036854775807}],"ref":"secret://env/NEW_REFERENCE_SENTINEL","taint":"SENSITIVE_LITERAL_SENTINEL"}`)
	write("plain.json", `{"ref":"PUBLIC_COUNTERPART_SENTINEL"}`)
	write("invalid.json", `{"x":"secret://invalid/INVALID_REFERENCE_SENTINEL"}`)

	write("validation.json", `{"type":"object","properties":{"port":{"type":"integer"},"token":{"const":"SCHEMA_CONTENT_SENTINEL"}}}`)
	write("valid.json", `{"port":9007199254740993}`)
	write("bad-schema-instance.json", `{"token":"VALUE_REFERENCE_SENTINEL"}`)
	write("pending.json", `{"token":"secret://env/SECRET_REFERENCE_SENTINEL"}`)
	write("malformed-schema.json", `{"pattern":"[SCHEMA_CONTENT_SENTINEL"}`)

	invoke := func(t *testing.T, code int, args ...string) (string, string) {
		t.Helper()
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		cmd.Env = []string{"STRATUM_TEST_HOST=ordinary=host", "SECRET_REFERENCE_SENTINEL=SCHEMA_CONTENT_SENTINEL"}
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		actual := 0
		if err != nil {
			var exit *exec.ExitError
			if !errors.As(err, &exit) {
				t.Fatal(err)
			}
			actual = exit.ExitCode()
		}
		for _, sentinel := range []string{"REFERENCE_SENTINEL", "SENSITIVE_LITERAL_SENTINEL", "PUBLIC_COUNTERPART_SENTINEL", "SCHEMA_CONTENT_SENTINEL", "secret://"} {
			if strings.Contains(stdout.String(), sentinel) || strings.Contains(stderr.String(), sentinel) {
				t.Fatal("inspection exposed a guarded value")
			}
		}
		if actual != code {
			t.Fatalf("exit for %q = %d, want %d\nstdout %q\nstderr %q", args, actual, code, stdout.String(), stderr.String())
		}
		return stdout.String(), stderr.String()
	}
	call := func(t *testing.T, code int, args ...string) (string, string) {
		t.Helper()
		out, diagnostic := invoke(t, code, args...)
		if code == 0 && diagnostic != "" || code != 0 && out != "" {
			t.Fatalf("unexpected stdout/stderr for exit %d: %q / %q", code, out, diagnostic)
		}
		return out, diagnostic
	}

	t.Run("help and usage", func(t *testing.T) {
		out, _ := call(t, 0, "explain", "--help")
		if !strings.Contains(out, "stratum [--manifest PATH] diff") {
			t.Fatal("help omitted commands")
		}
		for _, args := range [][]string{
			{}, {"diff", "old"}, {"diff", "old", "new", "--unknown"}, {"explain", "/empty"},
		} {
			_, diagnostic := call(t, 2, args...)
			if !strings.Contains(diagnostic, "Try stratum --help.") {
				t.Fatal("missing usage diagnostic")
			}
		}
	})
	t.Run("path errors and configuration errors", func(t *testing.T) {
		for _, path := range []string{"", "/missing", "/list/0", "/~2"} {
			_, diagnostic := call(t, 2, "explain", path, "--env", "old", "--json")
			if !strings.HasPrefix(diagnostic, "stratum: ") {
				t.Fatal("missing path diagnostic")
			}
		}
		_, diagnostic := call(t, 2, "diff", "old", "invalid", "--json")
		if !strings.Contains(diagnostic, "malformed or unsupported secret reference") {
			t.Fatal("missing invalid reference diagnostic")
		}
		_, diagnostic = call(t, 2, "diff", "old", "missing")
		if !strings.Contains(diagnostic, "environment is not defined") {
			t.Fatal("missing unknown environment diagnostic")
		}
	})
	t.Run("explain", func(t *testing.T) {
		out, _ := call(t, 0, "--manifest", "./stratum.toml", "--json", "explain", "--env=new", "/taint")
		var report struct {
			Path, Kind, Value string
			Sensitive         bool
			History           []struct {
				Value     string
				Sensitive bool
				Source    struct{ File string }
			}
			Winner struct{ File string }
		}
		if err := json.Unmarshal([]byte(out), &report); err != nil {
			t.Fatal(err)
		}
		if report.Path != "/taint" || report.Kind != "string" || report.Value != "<redacted>" ||
			!report.Sensitive || len(report.History) != 2 || !strings.HasSuffix(report.Winner.File, "/new.json") {
			t.Fatal("incorrect explanation")
		}
		for i, file := range []string{"old.json", "new.json"} {
			if mark := report.History[i]; !mark.Sensitive || mark.Value != "<redacted>" || !strings.HasSuffix(mark.Source.File, "/"+file) {
				t.Fatal("incorrect history")
			}
		}
		text, _ := call(t, 0, "explain", "/taint", "--env", "new")
		if strings.Count(text, "<redacted>") != 3 {
			t.Fatal("missing text redaction")
		}
		text, _ = call(t, 0, "explain", "/host", "--env", "new")
		if !strings.Contains(text, `"/host" string "ordinary=host"`) || !strings.Contains(text, `winner host "STRATUM_TEST_HOST"`) {
			t.Fatalf("incorrect host provenance: %q", text)
		}
		out, _ = call(t, 0, "explain", "/a~1b~0", "--env", "old", "--json")
		if !strings.Contains(out, `"kind":"null","sensitive":false,"value":null`) {
			t.Fatal("escaped null key did not explain")
		}
		out, _ = call(t, 0, "explain", "/empty", "--env", "old")
		if !strings.HasPrefix(out, `"/empty" map {}`) {
			t.Fatal("empty map did not explain")
		}
	})
	t.Run("verify", func(t *testing.T) {
		out, _ := call(t, 0, "verify", "--env", "old", "--json")
		if out != "{\"status\":\"ok\",\"schema\":\"not_configured\"}\n" {
			t.Fatalf("incorrect no-schema report: %q", out)
		}
		out, _ = call(t, 0, "--json", "verify", "--env=valid_schema", "--manifest=./stratum.toml")
		if out != "{\"status\":\"ok\",\"schema\":\"validated\"}\n" {
			t.Fatalf("incorrect schema report: %q", out)
		}
		out, diagnostic := invoke(t, 2, "verify", "--env", "pending_schema", "--json")
		if out != "{\"status\":\"incomplete\",\"schema\":\"incomplete\"}\n" ||
			!strings.Contains(diagnostic, "schema validation incomplete") {
			t.Fatalf("incorrect incomplete report: %q / %q", out, diagnostic)
		}
		_, diagnostic = call(t, 2, "verify", "--env", "pending_schema")
		if !strings.Contains(diagnostic, "schema validation incomplete") {
			t.Fatal("missing incomplete diagnostic")
		}
		_, diagnostic = call(t, 2, "verify", "--env", "invalid_schema", "--json")
		if diagnostic != "stratum: configuration does not satisfy schema at JSON Pointer \"/token\"\n" {
			t.Fatalf("unexpected diagnostic: %q", diagnostic)
		}
		_, diagnostic = call(t, 2, "verify", "--env", "bad_schema", "--json")
		if !strings.Contains(diagnostic, "invalid JSON Schema") {
			t.Fatal("verify must compile schema before reporting unresolved references")
		}
		for _, args := range [][]string{
			{"verify"}, {"verify", "valid_schema", "--env", "valid_schema"}, {"verify", "--env", "invalid"},
		} {
			call(t, 2, args...)
		}
	})

	t.Run("diff", func(t *testing.T) {
		jsonOut, _ := call(t, 0, "diff", "old", "--json", "new")
		again, _ := call(t, 0, "--json", "diff", "old", "new")
		if jsonOut != again || !json.Valid([]byte(jsonOut)) {
			t.Fatal("diff JSON was invalid or nondeterministic")
		}
		var records []struct {
			Path, Change string
			Old, New     *struct {
				Kind      string
				Sensitive bool
				Value     json.RawMessage
			}
		}
		if err := json.Unmarshal([]byte(jsonOut), &records); err != nil {
			t.Fatal(err)
		}
		var paths []string
		for _, record := range records {
			paths = append(paths, record.Path)
			if record.Path == "/ref" || record.Path == "/taint" {
				if record.Change != "changed" || record.Old == nil || record.New == nil ||
					!record.Old.Sensitive || !record.New.Sensitive {
					t.Fatal("missing redacted change")
				}
			}
		}
		if !slices.Equal(paths, []string{"/host", "/list", "/ref", "/taint"}) ||
			!strings.Contains(jsonOut, "9223372036854775807") || !strings.Contains(jsonOut, `"kind":"float"`) {
			t.Fatal("missing paths or nested numeric types")
		}
		out, _ := call(t, 0, "diff", "old", "plain")
		if !strings.Contains(out, `changed "/ref" old string <redacted> new string <redacted>`) ||
			!strings.Contains(out, `removed "/taint" old string <redacted>`) {
			t.Fatal("sensitive and ordinary counterpart not redacted")
		}
		out, _ = call(t, 0, "diff", "old", "old", "--json")
		if out != "[]\n" {
			t.Fatal("empty diff is not an empty JSON array")
		}
		out, _ = call(t, 0, "diff", "new", "new")
		if out != "" {
			t.Fatal("empty text diff wrote output")
		}
	})
}
