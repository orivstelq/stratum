# Architecture RFC 001

Status: proposed baseline; implementation has not started.

## Decisions

- Go, single CLI binary; macOS and Linux first. Windows deferred to avoid premature process and filesystem portability claims.
- In-memory typed tree, ordered merge and provenance chain; no database or daemon. Keep parsing, resolution and presentation separate only where correctness requires it.
- Standard configuration formats, maintained parsers and JSON Schema validation. Select dependencies after comparing duplicate-key handling, source location support, licensing and maintenance.
- Explicit environment mapping instead of ambient inheritance. Secret references remain unresolved in inspection. Do not build a general secret manager.
- No claim of secure memory erasure in Go. Treat trusted manifests and commands as code-equivalent inputs. Child output is outside Stratum's redaction guarantee.

## Before engine implementation

Approve manifest grammar and fixtures; key-path syntax; number/null/array rules; parser rejection policy; resource limits; provenance representation; secret taint and schema validation semantics; output and exit-code contract. Record decisions here and keep SPEC.md synchronized. No dependency lock or performance claim until verified.
