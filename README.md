# Stratum

A local command-line tool for deterministic configuration resolution, provenance and environment comparison. See [SPEC.md](SPEC.md) for the proposed v1 contract and [ARCHITECTURE.md](ARCHITECTURE.md) for design decisions.

Run these commands from the repository root with Go 1.27.4:

```sh
go run ./cmd/stratum --manifest examples/inspection/stratum.toml explain /service/workers --env production
go run ./cmd/stratum --manifest examples/inspection/stratum.toml diff base production
```

The explanation shows the production value and both source revisions in application order. The diff reports the worker count changing from 2 to 4 and exits successfully. Add `--json` for machine-readable output with explicit value kinds. An empty text diff produces no output. An empty JSON diff produces `[]`.
