package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/orivstelq/stratum/internal/config"
	"github.com/orivstelq/stratum/internal/process"
)

func runChild(manifest *config.Manifest, opts options, host map[string]string, stdin, stdout, stderr *os.File, shutdown <-chan os.Signal) int {
	resolved, err := manifest.Resolve(opts.env, host)
	if err != nil {
		return configError(stderr, err)
	}
	runtime, err := config.PrepareRuntime(resolved, host)
	if errors.Is(err, config.ErrSecret) {
		fmt.Fprintf(stderr, "stratum: %v\n", err)
		return 3
	}
	if err != nil {
		return configError(stderr, err)
	}
	env, err := config.ChildEnvironment(runtime, resolved.Options, host)
	if err != nil {
		return configError(stderr, err)
	}
	status, err := process.Launch(opts.child, env, stdin, stdout, stderr, shutdown)
	switch {
	case err == nil:
		return status
	case errors.Is(err, process.ErrCommand), errors.Is(err, process.ErrPath):
		return configError(stderr, err)
	default:
		fmt.Fprintf(stderr, "stratum: %v\n", err)
		return 4
	}
}
