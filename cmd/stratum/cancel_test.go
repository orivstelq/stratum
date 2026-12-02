package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/orivstelq/stratum/internal/config"
)

func TestPendingShutdownDuringPreparation(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "stratum.toml")
	if err := os.WriteFile(file, []byte("version=1\n[environments.empty]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := config.LoadManifest(file)
	if err != nil {
		t.Fatal(err)
	}
	output, err := os.CreateTemp(dir, "stderr")
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	shutdown := make(chan os.Signal, 1)
	shutdown <- syscall.SIGTERM
	code := runChild(m, options{env: "absent", child: []string{"/path/unused"}}, nil, nil, nil, output, shutdown)
	info, err := output.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if code != 143 || info.Size() != 0 {
		t.Fatalf("queued cancellation: exit %d, diagnostic bytes %d", code, info.Size())
	}
}
