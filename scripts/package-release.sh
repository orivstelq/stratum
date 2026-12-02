#!/usr/bin/env bash
# Build on Linux using GNU tar and gzip. Run from the repository root.
set -euo pipefail
export LC_ALL=C TZ=UTC GOTOOLCHAIN=local GOENV=off GOFLAGS= GOEXPERIMENT= GOTELEMETRY=off
unset TAR_OPTIONS GZIP

if [[ $# != 3 || ! $1 =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ || ! $2 =~ ^[0-9a-f]{40}(-dirty)?$ ]]; then
  printf '%s\n' 'Usage: scripts/package-release.sh VERSION COMMIT EMPTY_OUTPUT_DIRECTORY' >&2
  exit 2
fi
version=$1 commit=$2 output=$3
expected_go=$(awk '$1 == "go" { print "go" $2; exit }' go.mod)
if [[ $(go env GOVERSION) != "$expected_go" ]]; then
  printf 'Release build requires %s\n' "$expected_go" >&2
  exit 2
fi
mkdir -p "$output"
output=$(cd "$output" && pwd -P)
if [[ -n $(find "$output" -mindepth 1 -maxdepth 1 -print -quit) ]]; then
  printf '%s\n' 'Release output directory must be empty' >&2
  exit 2
fi
scratch=$(mktemp -d "${TMPDIR:-/tmp}/stratum-release.XXXXXX")
trap 'rm -rf "$scratch"' EXIT
archives=()

for target in linux-amd64 darwin-arm64; do
  name=stratum-$version-$target
  root=$scratch/$name
  mkdir -p "$root/docs" "$root/examples"
  cp README.md CHANGELOG.md SECURITY.md THIRD_PARTY_NOTICES.md SPEC.md ARCHITECTURE.md "$root/"
  cp docs/{installation,json-output,m6-audit}.md "$root/docs/"
  cp -R licenses "$root/"
  cp -R examples/quickstart "$root/examples/"
  if [[ -f LICENSE ]]; then
    cp LICENSE "$root/"
  fi
  GOOS=${target%-*} GOARCH=${target#*-} CGO_ENABLED=0 GOAMD64=v1 GOARM64=v8.0 \
    go build -trimpath -buildvcs=false \
    -ldflags "-s -w -buildid= -X main.buildVersion=$version -X main.buildCommit=$commit" \
    -o "$root/stratum" ./cmd/stratum
  find "$root" -type d -exec chmod 0755 {} +
  find "$root" -type f -exec chmod 0644 {} +
  chmod 0755 "$root/stratum"
  archive=$name.tar.gz
  tar --format=ustar --sort=name --mtime=@0 --owner=0 --group=0 --numeric-owner \
    -C "$scratch" -cf - "$name" | gzip -n -9 >"$output/$archive"

  gzip -t "$output/$archive"
  unpacked=$(mktemp -d "$scratch/unpack.XXXXXX")
  tar -xzf "$output/$archive" -C "$unpacked"
  diff -r "$root" "$unpacked/$name"
  test -x "$unpacked/$name/stratum"
  archives+=("$archive")
done

cd "$output"
sha256sum "${archives[@]}" >SHA256SUMS
sha256sum -c SHA256SUMS
