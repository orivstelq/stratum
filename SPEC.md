# Stratum v1 specification

Status: proposed implementation contract; review before coding.

## Scope

Stratum is a local Go CLI for deterministic configuration layering, provenance, structural comparison, schema validation and process execution on macOS and Linux. No cloud, AI, daemon, telemetry, custom encryption, plugin system or Windows support.

## Configuration

`stratum.toml` declares version 1 and named environments, each with ordered file layers, optional explicit imports, environment mappings, schema, exports and child environment allowlist. See `ARCHITECTURE.md` for the manifest grammar. Paths are relative to the declaring manifest. Reject unknown manifest fields, duplicate keys, cycles and missing inputs.

Accept TOML, YAML, JSON and a documented dotenv subset. Normalize to typed maps, arrays, strings, booleans, signed 64-bit integers, finite binary64 floats and null. Reject unsupported or ambiguous constructs, out-of-range numbers, invalid UTF-8 and duplicate keys. No implicit string conversion, interpolation or shell expansion. Dotenv and host variables are strings. File and key path are mandatory provenance; line and column are optional where reliably available.

Process layers in order. Recursively merge maps; replace arrays and same-type scalars. Reject type conflicts, including null transitions. Absence does not delete keys. Arrays are atomic for layering, diff and provenance. Preserve the winning source and ordered override history for each resolved terminal value, including empty maps. Use RFC 6901 JSON Pointer escaping for map paths. Sort output paths deterministically. See architecture for parser subsets and limits.

## Commands

- `stratum explain /KEY --env NAME`: typed value, source, override history.
- `stratum diff A B`: added, removed and changed paths, including types.
- `stratum verify --env NAME`: resolve and check configured schema.
- `stratum run --env NAME -- COMMAND [ARGS...]`: resolve, validate and execute directly, without a shell.

Use `--manifest PATH` (default `./stratum.toml`). Inspection commands support `--json`. Diagnostics go to stderr. Exit 0 for success (including a nonempty diff), 2 for usage/config/schema errors, 3 for secret failures, 4 for launch errors; run propagates child exit status. See architecture for signal behavior and output contracts.

## Secrets and execution

Recognize exact `secret://env/NAME` strings at map leaves as references to host environment secrets. Their logical type is string for merging; reject references inside arrays. Never resolve secrets for explain, diff or verify. A path with any secret reference in its history is sensitive; redact every value in that history, even if subsequently overridden by a literal. Diff reports reference identity changes without exposing references or values. Redact without hashes; never emit parser source excerpts or schema errors containing values.

Verify checks reference syntax. If a schema is configured and references remain unresolved, verify reports incomplete validation and exits 2; run resolves secrets and checks the actual schema before executing. Missing referenced secrets fail closed. No secret material is persisted. No claim of memory erasure or protection from privileged inspection or child output.

Export only explicitly mapped scalar values. Reject missing sources, null, invalid names, duplicate destinations and NUL. Child environment consists only of allowlisted host variables and exports; exports win. Require an absolute executable or search explicitly allowed/exported PATH; no ambient PATH lookup. Handle cancellation and process groups. Trusted manifests and commands are code-equivalent inputs.

## Verification

Test normal and failure cases: duplicate keys, parsing limits, types, precedence, provenance, cycles, diffs, schema failures, redaction, environment isolation, exit status and cancellation. Fuzz parsers; run relevant race checks. Disable remote schema retrieval. Benchmark 10 layers / 5,000 keys with identified hardware and commands; 15 ms is exploratory. Release only after clean macOS/Linux integration and installation, dependency review, checksums and documented limitations.
