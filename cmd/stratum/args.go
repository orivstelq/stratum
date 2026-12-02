package main

import (
	"errors"
	"strings"
)

const usage = `Usage:
  stratum [--manifest PATH] explain /POINTER --env NAME [--json]
  stratum [--manifest PATH] diff OLD NEW [--json]
  stratum [--manifest PATH] verify --env NAME [--json]
  stratum [--manifest PATH] run --env NAME -- COMMAND [ARGS...]
  stratum [explain|diff|verify|run] --help
  stratum --version

The default manifest is ./stratum.toml. Options may appear before or after
operands. Use -- to end option parsing.
`

type options struct {
	command, manifest, env string
	operands, child        []string
	json, help             bool
}

func parseArgs(args []string) (options, error) {
	opts := options{manifest: "./stratum.toml"}
	seen := make(map[string]bool)
	positional := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !positional && arg == "--" {
			if opts.command == "run" {
				opts.child = args[i+1:]
				break
			}
			positional = true
			continue
		}
		if positional || !strings.HasPrefix(arg, "-") {
			if opts.command == "" {
				switch arg {
				case "explain", "diff", "verify", "run":
					opts.command = arg
				default:
					return options{}, errors.New("unknown command")
				}
			} else {
				opts.operands = append(opts.operands, arg)
			}
			continue
		}

		name, value, assigned := strings.Cut(arg, "=")
		if name == "-h" {
			name = "--help"
		}
		if seen[name] {
			return options{}, errors.New("option repeated")
		}
		seen[name] = true
		switch name {
		case "--json", "--help":
			if assigned {
				return options{}, errors.New("switch does not take a value")
			}
			opts.json = opts.json || name == "--json"
			opts.help = opts.help || name == "--help"
		case "--manifest", "--env":
			if !assigned && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				value = args[i]
			}
			if value == "" {
				return options{}, errors.New("option requires a value")
			}
			if name == "--manifest" {
				opts.manifest = value
			} else {
				opts.env = value
			}
		default:
			return options{}, errors.New("unknown option")
		}
	}

	if opts.help {
		if len(opts.operands) != 0 || opts.child != nil || len(seen) != 1 {
			return options{}, errors.New("help accepts only an optional command")
		}
		return opts, nil
	}
	switch opts.command {
	case "explain":
		if len(opts.operands) != 1 || opts.env == "" {
			return options{}, errors.New("explain requires one pointer and --env NAME")
		}
	case "verify":
		if len(opts.operands) != 0 || opts.env == "" {
			return options{}, errors.New("verify requires --env NAME")
		}
	case "diff":
		if len(opts.operands) != 2 || opts.env != "" {
			return options{}, errors.New("diff requires two environment names")
		}
	case "run":
		if opts.json {
			return options{}, errors.New("--json is unsupported for run")
		}
		if len(opts.operands) != 0 || opts.env == "" || len(opts.child) == 0 || opts.child[0] == "" {
			return options{}, errors.New("run requires --env NAME -- COMMAND [ARGS...]")
		}
	default:
		return options{}, errors.New("expected explain, diff, verify, or run")
	}
	return opts, nil
}
