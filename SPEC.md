# Stratum v1 — specification

Status: initial RFC baseline; approve changes before implementation.

## Problem and scope

Stratum is a local-first Go CLI for deterministic configuration layering, provenance, structural environment comparison, validation and process execution. Initial targets are macOS and Linux. No cloud service, daemon, AI, custom encryption, plugin system or Windows support.

## Configuration contract

`stratum.toml` declares named environments, ordered file layers, optional imports, explicit host-environment mappings, optional schema and export mappings. Resolve paths relative to the declaring manifest. Reject import cycles and missing required inputs. Define the precise manifest syntax and fixtures before implementing parsers.

Support TOML, YAML, JSON and dotenv. Normalize to a typed tree of maps, arrays, strings, booleans, numbers and null. Reject duplicate keys, unsupported types and ambiguous or unsafe constructs; define supported numeric range and YAML subset explicitly. Dotenv and host variables are strings; never infer scalar types from their spelling. No interpolation or shell expansion in v1. Preserve file paths and key paths, plus source line/column where accurately available.

Process layers in declared order. Recursively merge maps; replace arrays and same-type scalar values. Reject incompatible types, including null transitions unless explicitly specified by a future RFC. Absent keys are not deletions. Preserve winner and ordered override history for resolved leaves; handle subtree replacement without stale provenance. Output ordering is deterministic. Use explicit mappings for ambient variables; never implicitly import all host variables.

## CLI

- `stratum explain KEY --env NAME`: typed value, source and override history.
- `stratum diff A B`: added, removed and changed paths; compare types and values, not textual formatting.
- `stratum verify --env NAME`: resolve and validate against configured JSON Schema.
- `stratum run --env NAME -- COMMAND [ARGS...]`: validate and execute without shell interpolation.

Inspection supports stable machine-readable JSON and plain terminal output. Document key-path escaping, output contract and exit statuses before implementation. Diagnostics go to stderr. Propagate child exit status and document collisions with tool errors.

## Secrets and execution

V1 supports explicit references to named host environment secrets (`secret://env/NAME`); no external command or keychain adapters initially. Secret references are typed internally and taint override history and diagnostics. Never resolve secret material for inspection. Diff compares reference identity, not secret contents; label results accordingly. Verify validates reference declarations without claiming to validate unresolved secret contents. Run resolves required secrets just before execution and validates actual values without emitting sensitive schema diagnostics. Missing or invalid required secrets fail closed. Redact known sensitive values without hashes; avoid printing raw parser excerpts or configuration dumps in errors. No decrypted secret files or persistent resolved state. No claim of memory locking or protection from privileged inspection or child output.

Export only explicitly mapped values with defined string encoding. Reject duplicate exports, invalid environment names and NUL values. Child inherits only explicitly allowed environment variables. Resolve executables under a documented explicit PATH policy; no shell by default. Handle cancellation and process-group signaling on supported Unix platforms. Untrusted manifests and executed programs are outside the security boundary; document this clearly.

## Verification

Tests cover precedence, type stability, duplicates, cycles, provenance, structural diffs, schema failures, secret redaction, process environment and exit status, cancellation, malformed inputs and limits. Add deterministic fixtures, fuzz targets and relevant race checks. Disable remote schema fetching. Document resource limits. Benchmark resolution of 10 layers / 5,000 keys; 15 ms is exploratory, not a release claim. Measure on identified hardware with reproducible commands. Release only after clean macOS/Linux installation and integration tests, dependency review, checksums, and honest limitations.
