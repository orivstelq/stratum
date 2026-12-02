package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/orivstelq/stratum/internal/config"
	"github.com/orivstelq/stratum/internal/inspect"
)

func main() {
	os.Exit(run(os.Args[1:], os.Environ(), os.Stdin, os.Stdout, os.Stderr))
}

func run(args, environ []string, stdin, stdout, stderr *os.File) int {
	if len(args) == 1 && args[0] == "--version" {
		if _, err := fmt.Fprintln(stdout, versionLine()); err != nil {
			return outputError(stderr)
		}
		return 0
	}
	opts, err := parseArgs(args)
	if err != nil {
		fmt.Fprintf(stderr, "stratum: %v\n", err)
		fmt.Fprintln(stderr, "Try stratum --help.")
		return 2
	}
	if opts.help {
		if _, err := io.WriteString(stdout, usage); err != nil {
			return outputError(stderr)
		}
		return 0
	}
	var shutdown chan os.Signal
	if opts.command == "run" {
		shutdown = make(chan os.Signal, 2)
		signal.Notify(shutdown, syscall.SIGINT, syscall.SIGTERM)
		defer signal.Stop(shutdown)
	}
	manifest, err := config.LoadManifest(opts.manifest)
	if status := pendingShutdown(shutdown); status != 0 {
		return status
	}
	if err != nil {
		return configError(stderr, err)
	}
	host := make(map[string]string)
	for _, entry := range environ {
		name, value, ok := strings.Cut(entry, "=")
		if ok {
			host[name] = value
		}
	}
	if opts.command == "run" {
		return runChild(manifest, opts, host, stdin, stdout, stderr, shutdown)
	}
	if opts.command == "verify" {
		return verify(manifest, opts, host, stdout, stderr)
	}
	if opts.command == "explain" {
		result, err := manifest.Resolve(opts.env, host)
		if err != nil {
			return configError(stderr, err)
		}
		report, err := inspect.Explain(result.Root, opts.operands[0])
		if err != nil {
			return configError(stderr, err)
		}
		if opts.json {
			err = json.NewEncoder(stdout).Encode(report)
		} else {
			_, err = io.WriteString(stdout, report.Text())
		}
		if err != nil {
			return outputError(stderr)
		}
		return 0
	}

	before, err := manifest.Resolve(opts.operands[0], host)
	if err != nil {
		return configError(stderr, err)
	}
	after, err := manifest.Resolve(opts.operands[1], host)
	if err != nil {
		return configError(stderr, err)
	}
	if err := writeDiff(stdout, inspect.Diff(before.Root, after.Root), opts.json); err != nil {
		return outputError(stderr)
	}
	return 0
}

func configError(stderr io.Writer, err error) int {
	fmt.Fprintf(stderr, "stratum: %v\n", err)
	return 2
}

func outputError(stderr io.Writer) int {
	fmt.Fprintln(stderr, "stratum: cannot write output")
	return 2
}

func writeDiff(w io.Writer, changes iter.Seq[inspect.Change], machine bool) error {
	if !machine {
		for change := range changes {
			if _, err := io.WriteString(w, change.Text()); err != nil {
				return err
			}
		}
		return nil
	}

	// Write a single JSON array without accumulating every rendered path.
	separator := "["
	for change := range changes {
		data, err := json.Marshal(change)
		if err != nil {
			return err
		}
		if _, err := io.WriteString(w, separator); err != nil {
			return err
		}
		if _, err := w.Write(data); err != nil {
			return err
		}
		separator = ","
	}
	if separator == "[" {
		_, err := io.WriteString(w, "[]\n")
		return err
	}
	_, err := io.WriteString(w, "]\n")
	return err
}

func verify(manifest *config.Manifest, opts options, host map[string]string, stdout, stderr io.Writer) int {
	resolved, err := manifest.Resolve(opts.env, host)
	if err != nil {
		return configError(stderr, err)
	}
	result, verifyErr := config.Verify(resolved)
	if verifyErr != nil && !errors.Is(verifyErr, config.ErrVerificationIncomplete) {
		return configError(stderr, verifyErr)
	}
	if opts.json {
		err = json.NewEncoder(stdout).Encode(result)
	} else if verifyErr == nil {
		message := "configuration verified against schema"
		if result.Schema == "not_configured" {
			message = "configuration verified (no schema)"
		}
		_, err = fmt.Fprintln(stdout, message)
	}
	if err != nil {
		return outputError(stderr)
	}
	if verifyErr != nil {
		return configError(stderr, verifyErr)
	}
	return 0
}
