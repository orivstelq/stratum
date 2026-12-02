# Stratum

A local command-line tool for deterministic configuration resolution, provenance and environment comparison. See [SPEC.md](SPEC.md) for the proposed v1 contract and [ARCHITECTURE.md](ARCHITECTURE.md) for design decisions.

Run these commands from the repository root with Go 1.27.4:

```sh
go run ./cmd/stratum --manifest examples/inspection/stratum.toml explain /service/workers --env production
go run ./cmd/stratum --manifest examples/inspection/stratum.toml diff base production
```

The explanation shows the production value and both source revisions in application order. The diff reports the worker count changing from 2 to 4 and exits successfully. Add `--json` for machine-readable output with explicit value kinds. An empty text diff produces no output. An empty JSON diff produces `[]`.

## Validation

```sh
go run ./cmd/stratum --manifest examples/validation/stratum.toml verify --env local --json
go run ./cmd/stratum --manifest examples/validation/stratum.toml verify --env production --json
```

The local environment passes schema validation. The production environment reports incomplete validation because it has a winning secret reference. It exits 2 even when the corresponding environment variable exists. With no schema configured, `verify` checks configuration resolution and reference syntax.

Stratum supports JSON Schema drafts 4, 6, 7, 2019-09, and 2020-12, with 2020-12 as the default. Schemas are local JSON files. References may target pointers, anchors, and resources within the same document. Dialect declarations use the compiler's embedded standard metaschemas. Compilation has no filesystem or network loader.

Validation preserves exact signed 64-bit integers. Integral floats are checked as integers, and fractional floats use their shortest round-trip decimal representation. JSON Schema considers numerically equal integers and floats equal. Stratum's configuration layering still distinguishes these kinds. Validation applies no defaults or type coercions. Built-in `format` assertions apply through draft 7 and are annotations for the two newer standard dialects. Content keywords are annotations. Patterns use Go's regular expression engine.

Schema input shares the 4 MiB file cap, depth and node limits, and cumulative resolution budget. Numeric schema literals support up to 1,024 mantissa digits and exponent magnitudes up to 4,096. Cardinality constraints must fit a signed native integer. These bounds limit parsing and numeric conversion. Schema evaluation complexity still depends on the schema and instance.
