//go:build darwin || linux

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/orivstelq/stratum/internal/process"
)

func TestExecutableRun(t *testing.T) {
	dir := t.TempDir()
	bin, helper := filepath.Join(dir, "stratum"), filepath.Join(dir, "fixture-tool")
	goTool := filepath.Join(runtime.GOROOT(), "bin", "go")
	for _, target := range []struct{ packagePath, output string }{
		{".", bin}, {"./testdata/runhelper", helper},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		output, err := exec.CommandContext(ctx, goTool, "build", "-o", target.output, target.packagePath).CombinedOutput()
		cancel()
		if err != nil {
			t.Fatalf("build %s: %v\n%s", target.packagePath, err, output)
		}
	}
	write := func(file, text string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(text), mode); err != nil {
			t.Fatal(err)
		}
	}
	manifest := filepath.Join(dir, "stratum.toml")
	write("stratum.toml", `version=1
[environments.empty]
[environments.inherited]
inherit=["PATH"]
[environments.app]
layers=["values.json"]
schema="schema.json"
inherit=["KEEP","MISSING","PORT","PATH"]
exports={PORT="/port", PATH="/bin", TOKEN="/token"}
[environments.exports_missing]
exports={MISSING="/no-such-key"}
[environments.exports_nul]
layers=["values.json"]
exports={BAD="/nul"}
`, 0o600)
	write("values.json", fmt.Sprintf(`{"port":8080,"bin":%q,"token":"secret://env/RUN_REFERENCE_SENTINEL","nul":"BAD_ENV_SENTINEL\u0000"}`, dir), 0o600)
	write("schema.json", `{"properties":{"token":{"const":"TEST_SECRET_OK"}}}`, 0o600)
	write("no-interpreter", "echo FALLBACK_SENTINEL\n", 0o700)
	cwd := filepath.Join(dir, "work")
	if err := os.Mkdir(cwd, 0o700); err != nil {
		t.Fatal(err)
	}
	physicalCWD, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		t.Fatal(err)
	}
	newCommand := func(ctx context.Context, environment string, child ...string) *exec.Cmd {
		args := append([]string{"--manifest", manifest, "run", "--env", environment, "--"}, child...)
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Dir = cwd
		cmd.WaitDelay = time.Second
		cmd.Env = []string{}
		return cmd
	}
	invoke := func(t *testing.T, environment string, env []string, input string, child ...string) (int, string, string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		cmd := newCommand(ctx, environment, child...)
		cmd.Env = append(cmd.Env, env...)
		cmd.Stdin = strings.NewReader(input)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		if ctx.Err() != nil {
			t.Fatal(ctx.Err())
		}
		return childExitCode(t, err), stdout.String(), stderr.String()
	}

	t.Run("environment arguments cwd and stdio", func(t *testing.T) {
		env := []string{"KEEP=host=inherited", "PORT=old", "PATH=/unusable", "RUN_REFERENCE_SENTINEL=TEST_SECRET_OK", "UNLISTED=hidden"}
		args := []string{"--json", "--env", "-v", "--", "", "hello world", "line\nbreak", "$HOME"}
		child := append([]string{"fixture-tool", "report"}, args...)
		code, out, diagnostic := invoke(t, "app", env, "stdin\nwith\x00bytes", child...)
		if code != 0 || diagnostic != "child stderr\n" {
			t.Fatalf("status %d, stderr %q", code, diagnostic)
		}
		var report struct {
			Cwd, Input string
			Args, Env  []string
		}
		if err := json.Unmarshal([]byte(out), &report); err != nil {
			t.Fatal(err)
		}
		if report.Cwd != physicalCWD || report.Input != "stdin\nwith\x00bytes" || !slices.Equal(report.Args, args) ||
			!slices.Equal(report.Env, []string{"KEEP=host=inherited", "PATH=" + dir, "PORT=8080", "TOKEN=TEST_SECRET_OK"}) {
			t.Fatal("child did not receive the exact invocation directory, stdio, arguments and environment")
		}
		code, out, diagnostic = invoke(t, "empty", env, "", helper, "report")
		if code != 0 || diagnostic != "child stderr\n" {
			t.Fatalf("absolute command without PATH: %d, %q", code, diagnostic)
		}
		if err := json.Unmarshal([]byte(out), &report); err != nil || len(report.Env) != 0 {
			t.Fatal("empty allowlist inherited ambient variables")
		}
		code, out, diagnostic = invoke(t, "inherited", []string{"PATH=" + dir}, "", "fixture-tool", "exit", "0")
		if code != 0 || out != "" || diagnostic != "" {
			t.Fatalf("allowlisted PATH lookup: %d, %q, %q", code, out, diagnostic)
		}

	})

	t.Run("fails closed", func(t *testing.T) {
		for _, tc := range []struct {
			name, environment, command, diagnostic string
			env                                    []string
			code                                   int
		}{
			{"missing secret", "app", helper, "required secret is missing", nil, 3},
			{"actual secret fails schema", "app", helper, "does not satisfy schema", []string{"RUN_REFERENCE_SENTINEL=BAD_SECRET_SENTINEL"}, 2},
			{"present empty secret fails schema", "app", helper, "does not satisfy schema", []string{"RUN_REFERENCE_SENTINEL="}, 2},
			{"PATH not inherited", "empty", "fixture-tool", "not found in child PATH", []string{"PATH=" + dir}, 4},
			{"invalid later PATH entry", "inherited", "fixture-tool", "only nonempty absolute entries", []string{"PATH=" + dir + ":BAD_ENV_SENTINEL"}, 2},
			{"empty PATH entry", "inherited", "fixture-tool", "only nonempty absolute entries", []string{"PATH=:" + dir}, 2},
			{"relative executable", "empty", "./BAD_ARGUMENT_SENTINEL", "bare name or an absolute path", nil, 2},
			{"missing executable", "empty", filepath.Join(dir, "BAD_ARGUMENT_SENTINEL"), "cannot start child process", nil, 4},
			{"no shell fallback", "empty", filepath.Join(dir, "no-interpreter"), "cannot start child process", nil, 4},
			{"absent export", "exports_missing", helper, "export path does not exist", nil, 2},
			{"NUL export", "exports_nul", helper, "contains NUL", []string{"RUN_REFERENCE_SENTINEL=TEST_SECRET_OK"}, 2},
		} {
			t.Run(tc.name, func(t *testing.T) {
				code, out, diagnostic := invoke(t, tc.environment, tc.env, "", tc.command, "report", "BAD_ARGUMENT_SENTINEL")
				if strings.Contains(out, "SENTINEL") || strings.Contains(diagnostic, "SENTINEL") {
					t.Fatal("Stratum emitted a guarded value")
				}
				if code != tc.code || out != "" || !strings.Contains(diagnostic, tc.diagnostic) {
					t.Fatalf("status %d, stdout %q, stderr %q", code, out, diagnostic)
				}
			})
		}
	})

	t.Run("child exit statuses", func(t *testing.T) {
		for _, code := range []int{0, 2, 3, 4, 37, 255} {
			got, out, diagnostic := invoke(t, "empty", nil, "", helper, "exit", fmt.Sprint(code))
			if got != code || out != "" || diagnostic != "" {
				t.Fatalf("child exit %d: got %d, %q, %q", code, got, out, diagnostic)
			}
		}
		got, out, diagnostic := invoke(t, "empty", nil, "", helper, "signal")
		if got != 128+int(syscall.SIGTERM) || out != "" || diagnostic != "" {
			t.Fatalf("signaled child: got %d, %q, %q", got, out, diagnostic)
		}
	})

	t.Run("rapid child exits", func(t *testing.T) {
		for i := range 32 {
			got, out, diagnostic := invoke(t, "empty", nil, "", helper, "exit", fmt.Sprint(i))
			if got != i || out != "" || diagnostic != "" {
				t.Fatalf("rapid exit %d: got %d, %q, %q", i, got, out, diagnostic)
			}
		}
	})

	for _, tc := range []struct {
		name, leaderMode, memberMode string
		signal                       syscall.Signal
		wantLeader, wantMember       int
	}{
		{"SIGTERM forwarding", "exit", "exit", syscall.SIGTERM, 23, 23},
		{"SIGINT forwarding and leader escalation", "hold", "hold", syscall.SIGINT, 137, -1},
		{"group escalation after leader exits", "exit", "hold", syscall.SIGTERM, 23, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			cmd := newCommand(ctx, "empty", helper, "trap", tc.leaderMode)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			supervisor := startFixture(t, ctx, cmd)
			pid, group := fixtureReady(t, ctx, supervisor)
			leaderReaped := false
			t.Cleanup(func() {
				if !leaderReaped {
					_ = syscall.Kill(pid, syscall.SIGKILL)
				}
			})
			if pid != group || group == syscall.Getpgrp() {
				t.Fatal("child is not the leader of its own process group")
			}
			// Joining from the test process lets the test reap the group
			// member even when the leader exits before escalation.
			member := exec.CommandContext(ctx, helper, "trap", tc.memberMode)
			member.WaitDelay = time.Second
			member.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pgid: group}
			peer := startFixture(t, ctx, member)
			_, peerGroup := fixtureReady(t, ctx, peer)
			if peerGroup != group {
				t.Fatal("fixture did not join the child's process group")
			}

			started := time.Now()
			if err := cmd.Process.Signal(tc.signal); err != nil {
				t.Fatal(err)
			}
			wantLine := fmt.Sprintf("signal %d", tc.signal)
			if got := fixtureLine(t, ctx, supervisor); got != wantLine {
				t.Fatalf("leader did not receive signal: %q", got)
			}
			if got := fixtureLine(t, ctx, peer); got != wantLine {
				t.Fatalf("group member did not receive signal: %q", got)
			}
			if tc.signal == syscall.SIGINT {
				if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
					t.Fatal(err)
				}
				want := fmt.Sprintf("signal %d", syscall.SIGTERM)
				if a, b := fixtureLine(t, ctx, supervisor), fixtureLine(t, ctx, peer); a != want || b != want {
					t.Fatalf("second signal was not forwarded: leader %q, member %q", a, b)
				}
			}

			if got := childExitCode(t, fixtureWait(t, ctx, supervisor)); got != tc.wantLeader || stderr.Len() != 0 {
				t.Fatalf("supervisor exit %d, stderr %q", got, stderr.String())
			}
			if got := childExitCode(t, fixtureWait(t, ctx, peer)); got != tc.wantMember {
				t.Fatalf("group member exit %d, want %d", got, tc.wantMember)
			}
			if tc.wantMember == -1 {
				if status := member.ProcessState.Sys().(syscall.WaitStatus); status.Signal() != syscall.SIGKILL || time.Since(started) < process.ShutdownGrace-50*time.Millisecond {
					t.Fatal("group member was not escalated after the grace period")
				}
			}
			if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
				t.Fatalf("leader still exists after supervisor exit: %v", err)
			}
			leaderReaped = true
		})
	}
}

func childExitCode(t *testing.T, err error) int {
	t.Helper()
	if err == nil {
		return 0
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return exit.ExitCode()
}

type processFixture struct {
	lines <-chan string
	wait  <-chan error
}

func startFixture(t *testing.T, ctx context.Context, cmd *exec.Cmd) processFixture {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reader.Close() })
	cmd.Stdout = writer
	err = cmd.Start()
	writer.Close()
	if err != nil {
		t.Fatal(err)
	}
	lines := make(chan string, 4)
	wait := make(chan error, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		wait <- cmd.Wait()
	}()
	t.Cleanup(func() {
		select {
		case <-done:
		default:
			_ = cmd.Process.Kill()
			<-done
		}
	})
	go func() {
		defer close(lines)
		scanner := bufio.NewScanner(reader)
		for scanner.Scan() {
			select {
			case lines <- scanner.Text():
			case <-ctx.Done():
				return
			}
		}
	}()
	return processFixture{lines: lines, wait: wait}
}

func fixtureReady(t *testing.T, ctx context.Context, fixture processFixture) (int, int) {
	t.Helper()
	var pid, group int
	line := fixtureLine(t, ctx, fixture)
	if _, err := fmt.Sscanf(line, "ready %d %d", &pid, &group); err != nil || pid <= 0 || group <= 0 {
		t.Fatalf("invalid fixture readiness: %q", line)
	}
	return pid, group
}

func fixtureLine(t *testing.T, ctx context.Context, fixture processFixture) string {
	t.Helper()
	select {
	case line, ok := <-fixture.lines:
		if !ok {
			t.Fatal("fixture closed stdout before the expected event")
		}
		return line
	case <-ctx.Done():
		t.Fatal(ctx.Err())
		return ""
	}
}

func fixtureWait(t *testing.T, ctx context.Context, fixture processFixture) error {
	t.Helper()
	select {
	case err := <-fixture.wait:
		return err
	case <-ctx.Done():
		t.Fatal(ctx.Err())
		return ctx.Err()
	}
}
