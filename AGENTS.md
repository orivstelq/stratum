# Engineering instructions

- `SPEC.md` defines scope and semantics. Do not change its contract without approval. Read relevant sections and code; avoid broad scans unless required.
- Implement the current milestone only. No cloud, AI, telemetry, speculative flags, framework scaffolds or unrelated refactors.
- Prefer concrete Go types, clear control flow, domain-named packages and standard library primitives. Add dependencies only for justified correctness or maintenance needs. Do not implement general-purpose parsers or cryptography from scratch.
- Handle errors explicitly with operation and safe source context. Never expose secrets, raw sensitive input, or unsafe parser excerpts. Do not hide failures.
- Comments explain non-obvious invariants, OS behavior or trade-offs. CLI output is terse, script-friendly, stable and undecorated. Documentation uses factual prose and runnable examples, not marketing claims.
- Add focused tests for normal behavior and real failure modes. Run targeted tests first, then applicable regression checks. Do not weaken tests to obtain a pass. Include raw failure diagnostics when needed, redacting secrets.
- Measure performance before claiming it. Document unsupported behavior and security boundaries. Never invent results.
- Keep context and output economical: no source dumps, repetitive summaries, unnecessary dependencies or parallel agents. Reuse existing code. Report only changes, test results, blockers and decisions needing review.
- Do not commit, push, publish, buy services, or change global tooling without explicit user approval. Use real changes and accurate commit messages; never fabricate contribution history.


## Tool output integrity

RTK is optional development tooling. These rules override RTK.md.
Use unfiltered output for security audits, failing tests, compiler
diagnostics, benchmark evidence and release verification when needed.
Never infer success from compressed output alone.
