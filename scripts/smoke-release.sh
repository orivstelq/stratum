#!/usr/bin/env bash
set -euo pipefail

if [[ $# != 3 ]]; then
  printf '%s\n' 'Usage: scripts/smoke-release.sh VERSION COMMIT PACKAGE_DIRECTORY' >&2
  exit 2
fi
version=$1 commit=$2
cd "$3"
case "$(uname -s):$(uname -m)" in
  Linux:x86_64) target=linux-amd64 ;;
  Darwin:arm64) target=darwin-arm64 ;;
  *) printf '%s\n' 'Unsupported native smoke-test platform' >&2; exit 2 ;;
esac
if command -v sha256sum >/dev/null; then
  sha256sum -c SHA256SUMS
else
  shasum -a 256 -c SHA256SUMS
fi

name=stratum-$version-$target
gzip -t "$name.tar.gz"
scratch=$(mktemp -d "${TMPDIR:-/tmp}/stratum-release.XXXXXX")
trap 'rm -rf "$scratch"' EXIT
tar -xzf "$name.tar.gz" -C "$scratch"
root=$scratch/$name
mkdir "$scratch/bin"
install -m 0755 "$root/stratum" "$scratch/bin/stratum"
bin=$scratch/bin/stratum
cd "$root/examples/quickstart"
actual=$("$bin" --version)
printf '%s\n' "$actual"
[[ $actual == "stratum $version (commit $commit)" ]]
explanation=$("$bin" explain /service/workers --env production)
printf '%s\n' "$explanation"
[[ $explanation == '"/service/workers" int 4'$'\n'* ]]
change=$("$bin" diff base production)
printf '%s\n' "$change"
[[ $change == 'changed "/service/workers" old int 2 new int 4' ]]
verification=$("$bin" verify --env production --json)
printf '%s\n' "$verification"
[[ $verification == '{"status":"ok","schema":"validated"}' ]]
child=$("$bin" run --env production -- /usr/bin/printenv SERVICE_WORKERS)
printf '%s\n' "$child"
[[ $child == 4 ]]
rm "$bin"
[[ ! -e $bin ]]
