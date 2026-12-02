# M6 security audit and benchmarks

The audit started at main commit `85fcf41`. Stratum accepts trusted configuration and runs trusted executables. Its input budgets and explicit child environment reduce accidental exposure and resource use. The child runs with the user's access and can produce arbitrary output.

## Reproduced findings

| Severity | Baseline evidence | Fix |
| --- | --- | --- |
| Medium | `TestManifestPreservesSymlinkParentTraversal` selected a different layer than the operating system's lookup of the declared path. Eager path cleaning removed a symlink component before resolving the following parent component. The manifest filename had the same issue. | Preserve the path spelling used for filesystem lookup and provenance, including parent components after symlinks. Cover absolute and relative manifest names. |
| Medium | `TestChildEnvironmentAmplification` successfully built 64 output strings each containing the same 1 MiB source value. This exceeded 64 MiB once names and delimiters were included. | Count each final entry, including its name, equals sign and terminating NUL, before materializing any expanded entry. Reject payloads larger than 64 MiB. The platform can impose a lower exec limit. |
| Low | `TestPendingShutdownDuringPreparation` queued a SIGTERM notification before environment resolution. The command returned 2 and wrote a diagnostic from the next phase. | Check pending shutdown at preparation boundaries. A pending signal returns 128 plus the signal without starting the child. |
| Low in this application | Go advisories GO-2026-6629 and GO-2026-5970 affected the selected `golang.org/x/text v0.14.0` version. The source scan reported no reachable symbols or affected imported packages. | Upgrade to v0.41.0, the first version fixing both advisories. Source and module scans against the same snapshot returned no findings afterward. |

Parser review covered duplicate definitions, Unicode, numeric bounds, structural depth and node counts, unsupported constructs, and error sanitization. Resolver review covered repeated imports, cumulative accounting, stable ordering, and sticky sensitivity across overrides. Schema review covered explicit and embedded resource references, the deny-all loader, built-in metaschemas, exact integer conversion, and recursion. The added recursive test accepts progressing validation through 32 object levels, rejects a type mismatch at the leaf without printing its value, and checks a non-progressing self-reference fails safely.

Inspection and execution regressions exercise redaction in JSON and text, parse and reference errors, schema instance failures, and launch diagnostics. Process tests include 32 rapid exits per run, SIGINT followed by SIGTERM, group escalation when the leader exits early, and direct-child reaping. The three-run executable test passed on Linux.

## Darwin process-group correction

The initial native macOS 15 job received both child SIGTERM acknowledgments, then reported exit 4 in place of the leader's actual exit 23. Darwin's group signal can return `EPERM` when the group still contains only zombies. An absent group returns `ESRCH`, and signaling the unreaped zombie PID directly succeeds. The original job did not print the raw errno. [Initial job](https://github.com/orivstelq/stratum/actions/runs/46984599602/job/143834743886) · [Apple XNU source](https://github.com/apple-oss-distributions/xnu/blob/xnu-11417.140.69/bsd/kern/kern_sig.c)

Commit `f58d7c9` accepts Darwin group `EPERM` only when the kernel reports no live members. A live member or failed query preserves the error. The leader remains unreaped through escalation to prevent PID reuse. The correction added `golang.org/x/sys v0.50.0` for the Darwin process-group membership query.

## Dependency review

| Module | Version | Use | License |
| --- | --- | --- | --- |
| `github.com/pelletier/go-toml/v2` | v2.4.3 | TOML decoding | MIT |
| `go.yaml.in/yaml/v3` | v3.0.6 | YAML decoding | MIT and Apache-2.0 |
| `github.com/santhosh-tekuri/jsonschema/v6` | v6.0.3 | Offline schema compilation and validation | Apache-2.0 |
| `golang.org/x/text` | v0.41.0 | Transitive schema runtime dependency | BSD-3-Clause |
| `golang.org/x/sys` | v0.50.0 | Darwin process-group member query | BSD-3-Clause |
| `github.com/dlclark/regexp2` | v1.11.0 | Upstream schema-library tests | MIT |

The selected graph also contains `golang.org/x/mod v0.38.0`, `golang.org/x/sync v0.22.0` and `golang.org/x/tools v0.48.0` under BSD-3-Clause. These modules and `regexp2` are absent from the CLI's compiled package graph. TOML's lexical underflow check uses the pinned unstable parser API. YAML and TOML can allocate parser structures before Stratum counts the normalized nodes.

The local sandbox returned HTTP 403 for the live Go vulnerability database. The pinned scanner's local OSV reader worked with the Go team's public `golang/vulndb` snapshot at `d8a8b1ad05e834fdd40b66c80c618ec7a557ba53` (2026-11-24). These results apply to that snapshot and the scanned Linux build. CI uses the live database and fails if the scanner fails.

```sh
go install golang.org/x/vuln/cmd/govulncheck@v1.10.0
govulncheck -db "file://$VULNDB/data/osv" -show verbose -test ./...
govulncheck -C cmd/stratum -db "file://$VULNDB/data/osv" -scan module -show verbose
```

## Benchmark methodology and measurements

Go 1.27.4, Linux 6.18.64 amd64, Intel Xeon Platinum 8573C. The VM reported three CPUs and a two-CPU cgroup quota. The measured runs used `GOMAXPROCS=2` and three samples.

```sh
GOMAXPROCS=2 go test -run '^$' -bench . -benchmem -benchtime=300ms -count=3 -cpu=2 ./internal/config ./internal/inspect
```

The RFC workload uses ten JSON layers, each defining the same 5,000 flat keys with distinct integer values. The in-memory merge measures nine overlays on the first layer and excludes setup of the first map. The file-backed benchmark includes loading the manifest, reading and parsing all ten files, resolving, and constructing history. Generated files are prepared before timing. Reads use the operating system's available file cache. The provenance benchmark walks terminals, materializes each pointer and copies each winning value's history. Diff compares two pre-parsed 5,000-terminal trees with nested arrays and a 10% change rate. It excludes CLI rendering.

| Benchmark | Median ms/op | Sample range ms/op | Median B/op | Median allocs/op |
| --- | ---: | ---: | ---: | ---: |
| JSON parse, 5,000 keys | 3.53 | 3.02–3.56 | 1,765,317 | 30,054 |
| TOML parse, 5,000 keys | 64.51 | 64.27–65.75 | 2,490,019 | 15,847 |
| YAML parse, 5,000 keys | 12.59 | 12.51–15.17 | 4,147,112 | 54,857 |
| Dotenv parse, 5,000 keys | 2.60 | 2.58–2.68 | 1,590,694 | 10,053 |
| In-memory merge, 10 layers | 32.34 | 32.01–41.08 | 27,120,444 | 65,162 |
| File-backed resolution, 10 layers | 86.85 | 86.52–96.87 | 58,757,186 | 416,248 |
| Provenance, 10 layers | 9.28 | 8.94–10.69 | 11,360,384 | 10,001 |
| Structural diff, 5,000 keys | 8.74 | 8.47–8.78 | 2,929,590 | 15,966 |

An allocation profile attributed 90.15% of sampled provenance allocation to `Value.History`. Allocating the result once, including room for the winner, reduced the repeated-sample median from 30,560,392 to 11,360,384 B/op and from 15,001 to 10,001 allocations/op. Median time went from 12.95 to 9.28 ms/op. Tests protect revision order, sticky redaction metadata, and independence of the returned history slice. The 15 ms RFC target is exploratory.

## Verification and remaining boundaries

Local checks include formatting, vet, uncached tests, race tests, module integrity, a native build, CLI smoke runs, and Darwin arm64 cross-compilation. The workflow adds native Ubuntu 24.04 and macOS 15 jobs with pinned checkout, setup-go, Go and scanner versions. Pull requests receive read-only repository access and checkout leaves no credential in Git configuration. Hosted Linux amd64 and macOS arm64 verification both passed in [run 46985587924](https://github.com/orivstelq/stratum/actions/runs/46985587924) for corrective commit `f58d7c9`. Native macOS coverage included the original SIGTERM forwarding case and the new unreaped-leader regression. The unit test coverage profile measured 82.7% overall. The executable integration tests build a separate child binary, so their execution does not contribute to that profile. The final two-worker fuzz runs passed at about 31 seconds each with 23,437 JSON, 29,768 YAML, 176,726 TOML, and 40,095 dotenv executions.

```sh
gofmt -l cmd internal
go vet ./...
go test -count=1 -timeout=5m ./...
go test -race -count=1 -timeout=5m ./...
go test -count=3 -v -timeout=2m ./cmd/stratum -run '^TestExecutableRun$'
go test -count=1 -covermode=atomic -coverprofile=/tmp/stratum-cover.out ./...
go tool cover -func=/tmp/stratum-cover.out
go build ./...
go mod tidy -diff
go mod verify
git diff --check
for target in FuzzJSON FuzzYAML FuzzTOML FuzzDotenv; do
  GOMAXPROCS=2 GOMEMLIMIT=768MiB go test ./internal/config -run '^$' -fuzz "^${target}$" -fuzztime=30s -parallel=2 -timeout=90s
done
```

- A Linux pseudo-terminal probe observed a child reading from the controlling terminal stop in its background group. Sending SIGTERM to Stratum led to escalation and exit 137. Foreground job control would change who receives terminal-generated signals. Use redirected stdin for terminal readers.
- Shutdown during preparation is observed between phases. A single file read, parser call, or schema evaluation runs to completion before the next check. There is no separate schema evaluation work budget. Recursive composition and large validation workloads still require trusted input.
- Resolution follows symlinks and performs bounded reads on descriptors checked as regular files. Path checks are neither filesystem confinement nor wall-clock I/O deadlines.
- Group escalation applies to the launched process group and direct child. Descendants that escape the group can outlive Stratum. Reaping depends on OS scheduling and the child's ability to exit.
- Child output and privileged process inspection can expose child environment values. Stratum retains values, sources and history in memory and makes no memory-erasure guarantee. It recognizes only declared file-layer secret references as sensitive.
