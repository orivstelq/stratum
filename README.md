# Stratum

Stratum layers local configuration files, explains where each value came from, and compares environments structurally. It can validate the result against a local JSON Schema and run a command with an explicit child environment.

## Install

The planned v0.1.0 archives target **Linux amd64** and **macOS arm64**. The repository is currently private and the release is pending. Build from a checkout with Go 1.27.4 or later:

```sh
go install ./cmd/stratum
stratum --version
```

Add the Go install directory to your `PATH` if needed. See [installation](docs/installation.md) for binary installation, checksums, uninstall, and versioned `go install` access requirements.

## Quickstart

From a checkout or extracted archive, run:

```sh
cd examples/quickstart
stratum explain /service/workers --env production
stratum diff base production
stratum verify --env production --json
stratum run --env production -- /usr/bin/printenv SERVICE_WORKERS
```

```text
"/service/workers" int 4
winner file "/…/examples/quickstart/production.yaml":2:12
history int 2 file "/…/examples/quickstart/base.toml"
history int 4 file "/…/examples/quickstart/production.yaml":2:12
changed "/service/workers" old int 2 new int 4
{"status":"ok","schema":"validated"}
4
```

The example manifest imports the base environment, overrides the worker count, validates it, and exports it to the child:

```toml
version = 1

[environments.base]
layers = ["base.toml"]

[environments.production]
imports = ["base"]
layers = ["production.yaml"]
schema = "schema.json"
exports = { SERVICE_WORKERS = "/service/workers" }
```

Imports expand depth first in declaration order. Each environment applies its file layers and then its host mappings. Maps merge recursively, arrays replace as a whole, and scalar overrides must retain their type. Relative paths resolve from the manifest directory. See [the manifest contract](ARCHITECTURE.md#manifest).

## Commands and output

| Command | Result |
| --- | --- |
| `explain /POINTER --env NAME` | A terminal value, its winning source, and ordered revisions. |
| `diff OLD NEW` | Added, removed, or changed terminal paths in pointer order. An empty text diff is silent. |
| `verify --env NAME` | Configuration and reference syntax checks, plus schema validation when configured. |
| `run --env NAME -- COMMAND [ARGS...]` | Resolve runtime secrets, validate actual values, and launch the command directly. |

All four commands accept `--manifest PATH`, which defaults to `./stratum.toml`. The three inspection commands accept `--json`. See the [JSON output contract](docs/json-output.md). Diagnostics go to stderr.

| Exit | Meaning |
| --- | --- |
| 0 | Successful inspection, including a nonempty diff. |
| 2 | Usage, configuration, or schema error, including incomplete schema validation. |
| 3 | Runtime secret resolution failed. |
| 4 | Child launch or supervision failed. |
| Child status | `run` returns the child's ordinary exit status or 128 plus its terminating signal. |

## Formats and security boundaries

Layers support TOML, YAML, JSON, and a [literal dotenv subset](ARCHITECTURE.md#typed-tree-and-parsing). Inputs require valid UTF-8 and unique keys. Each format has restrictions, including no TOML timestamps and no YAML aliases, anchors, or explicit tags. Values retain their types, including the distinction between int64 and binary64 float. Dotenv and explicit host mappings produce strings.

Use trusted configuration and executables. Stratum follows symlinks, runs with the user's privileges, and does not confine filesystem access. It recognizes exact `secret://env/NAME` file-layer references and applies sticky redaction to inspection history. Inspection never resolves these references. With a schema configured, `verify` can report incomplete validation. `run` obtains only winning secrets before validating actual values. Ordinary strings and host mappings carry no automatic secret classification. Child output and privileged process inspection are outside the redaction guarantee.

A child receives only present allowlisted variables and explicit scalar exports, with exports taking precedence. Use an absolute executable path or supply a child `PATH` containing only nonempty absolute entries. Stratum forwards SIGINT and SIGTERM to the child group, escalates after one second, and reaps the direct child. Descendants can escape the group. Terminal descriptors pass through without foreground-group handoff, so terminal readers may stop. Use redirected input for those commands.

Schemas are local JSON files with in-document references. The compiler uses embedded standard metaschemas and has no filesystem or network loader. Drafts 4, 6, 7, 2019-09, and 2020-12 are supported, with 2020-12 the default. Validation preserves integer precision and uses JSON Schema numeric equality. It does not insert defaults or coerce strings. Schema parsing has input limits, while evaluation has no independent work budget. See the [audit and limits](docs/m6-audit.md).

## Performance

The M6 Linux amd64 benchmark measured median **86.85 ms** for file-backed resolution of 10 layers with 5,000 shared keys and **32.34 ms** for the in-memory merge. See the [hardware, allocation measurements, and commands](docs/m6-audit.md#benchmark-methodology-and-measurements). The 15 ms target is exploratory.
