//go:build darwin || linux

package process

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestExecutableLookup(t *testing.T) {
	dir := t.TempDir()
	first, second := filepath.Join(dir, "first"), filepath.Join(dir, "second")
	for _, path := range []string{first, second, filepath.Join(first, "directory")} {
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	makeFile := func(path string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(path, nil, mode); err != nil {
			t.Fatal(err)
		}
	}
	makeFile(filepath.Join(first, "tool"), 0o600)
	makeFile(filepath.Join(second, "tool"), 0o700)
	search := "PATH=" + first + ":" + second
	if got, err := executable("tool", []string{search}); err != nil || got != filepath.Join(second, "tool") {
		t.Fatalf("ordered PATH lookup: %q, %v", got, err)
	}
	if _, err := executable("directory", []string{search}); !errors.Is(err, errNoExecutable) {
		t.Fatalf("directory should be skipped: %v", err)
	}
	if got, err := executable(filepath.Join(second, "tool"), nil); err != nil || got != filepath.Join(second, "tool") {
		t.Fatalf("absolute command without PATH: %q, %v", got, err)
	}
	t.Setenv("PATH", second)
	for _, tc := range []struct {
		command, path string
		want          error
	}{
		{"tool", "", errNoExecutable},
		{"tool", "PATH=", ErrPath},
		{"tool", "PATH=" + second + ":", ErrPath},
		{"tool", "PATH=" + second + ":relative", ErrPath},
		{"tool", "PATH=:" + second, ErrPath},
		{"./tool", search, ErrCommand},
		{"relative/tool", search, ErrCommand},
	} {
		if _, err := executable(tc.command, []string{tc.path}); !errors.Is(err, tc.want) {
			t.Errorf("got %v, want %v", err, tc.want)
		}
	}
}

func TestQueuedShutdownPreventsLaunch(t *testing.T) {
	signals := make(chan os.Signal, 1)
	signals <- syscall.SIGTERM
	// The path cannot launch. A queued shutdown must win before StartProcess.
	code, err := Launch([]string{filepath.Join(t.TempDir(), "not-present")}, nil, nil, nil, nil, signals)
	if err != nil || code != 128+int(syscall.SIGTERM) {
		t.Fatalf("queued shutdown: %d, %v", code, err)
	}
}
