# Installation and release verification

Stratum supports Linux amd64 and macOS arm64.

## Prebuilt binary

Select the archive for the native platform:

- `stratum-v0.1.0-linux-amd64.tar.gz` for Linux on x86-64.
- `stratum-v0.1.0-darwin-arm64.tar.gz` for macOS on Apple silicon.

When installing from a tagged release, download the selected archive and `SHA256SUMS` from that release. [GitHub releases](https://github.com/orivstelq/stratum/releases)

From the download directory, set `target` to the appropriate value and run:

```sh
(
  set -e
  target=linux-amd64               # Use darwin-arm64 on Apple silicon.
  name="stratum-v0.1.0-$target"
  archive="$name.tar.gz"
  awk -v file="$archive" '$2 == file { print; n++ } END { if (n != 1) exit 1 }' \
    SHA256SUMS > "$archive.sha256"
  if command -v sha256sum >/dev/null; then
    sha256sum -c "$archive.sha256"
  else
    shasum -a 256 -c "$archive.sha256"
  fi
  gzip -t "$archive"
  tar -xzf "$archive"
  mkdir -p "$HOME/.local/bin"
  install -m 0755 "$name/stratum" "$HOME/.local/bin/stratum"
  "$HOME/.local/bin/stratum" --version
)
```

Use a new download directory to avoid overwriting an earlier extraction. Add `$HOME/.local/bin` to `PATH` if needed. Checksums detect corruption and rely on obtaining `SHA256SUMS` from the trusted release. The archive also includes the quickstart and third-party notices.

To uninstall, remove the binary from the location you chose. The example command is `rm "$HOME/.local/bin/stratum"`. Remove the extracted bundle separately if desired. Your manifests and layer files are independent of the installation.

## Go source installation

Use Go 1.27.4 or later. From a checkout of the desired revision:

```sh
go install -trimpath ./cmd/stratum
```

The binary is written to `GOBIN` if configured, or the first Go workspace entry's `bin` directory. Remove that installed binary to uninstall.

Given an existing tag, use the module path and version:

```sh
go install github.com/orivstelq/stratum/cmd/stratum@v0.1.0
```

`--version` prints the build version and commit when available. Source builds can show `devel`, a `-dirty` commit suffix, or `unknown` when the build has no commit metadata.

## Release preparation

On Linux with GNU tar and gzip, the pinned Go toolchain, and a clean release checkout:

```sh
scripts/package-release.sh v0.1.0 "$(git rev-parse HEAD)" dist
scripts/smoke-release.sh v0.1.0 "$(git rev-parse HEAD)" dist
```

The packaging script requires an empty output directory. It builds both targets with CGO disabled and trimmed paths, normalizes archive metadata, checks the gzip stream, verifies extracted contents, and writes and checks `SHA256SUMS`. Rebuilding with the same inputs and tools produces the same archive bytes. The smoke script exercises the binary matching the native platform.

The tag-only publication workflow reruns native verification and checks each archived binary on its matching OS before publishing. Both archives must include the approved [project license](../LICENSE) before publication.
