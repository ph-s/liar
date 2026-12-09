#!/usr/bin/env bash
# The licences of what the liar binary links, for every system a release is built for.
#
#   scripts/licenses.sh check         # fails on a module under a forbidden or restricted licence
#   scripts/licenses.sh save <dir>    # copies every linked module's licence and NOTICE into <dir>
#
# The modules a binary links differ by system (cobra links inconshreveable/mousetrap on Windows
# only), so each step runs once per GOOS and GOARCH, and save merges what each run wrote. save
# adds the Go standard library's licence as go/LICENSE: go-licenses leaves the standard library
# out, and every binary links it.
#
# go-licenses is installed for this machine into a temporary directory and run from there with
# GOOS and GOARCH set. `go run` would build it for the target system and fail to start it, and
# a `tool` line in go.mod would put its dependencies in every contributor's go.sum.
# `go install pkg@version` is verified against the Go checksum database.
set -euo pipefail

cd "$(dirname "$0")/.."

die() {
  echo "licenses: $*" >&2
  exit 1
}

version="$(sed -n 's/^GO_LICENSES_VERSION=//p' versions.env)"
[ -n "$version" ] || die "versions.env has no GO_LICENSES_VERSION"

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

# A bare GOOS or GOARCH from the caller would build the tool for the wrong system.
GOOS='' GOARCH='' GOBIN="$tmp/bin" go install "github.com/google/go-licenses/v2@v$version"

targets=(linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64)

# run <target> <args>: go-licenses over the targets' packages. Its warnings about assembly it
# cannot read for imports go to stderr; the modules it reports are found through the Go files.
run() {
  local target=$1
  shift
  GOOS="${target%/*}" GOARCH="${target#*/}" "$tmp/bin/go-licenses" "$@"
}

case "${1:-}" in
  check)
    for target in "${targets[@]}"; do
      echo "licenses: $target" >&2
      run "$target" check ./cmd/liar --disallowed_types=forbidden,restricted
    done
    ;;
  save)
    out="${2:-}"
    [ -n "$out" ] || die "save needs a directory"
    rm -rf "$out"
    mkdir -p "$out/go"
    for target in "${targets[@]}"; do
      # liar's own licence ships beside the folder, as LICENSE.
      run "$target" save ./cmd/liar --ignore github.com/ph-s/liar --save_path="$tmp/save/$target"
      # go-licenses keeps the module cache's read-only mode, which the next target's copy of
      # the same file could not overwrite.
      chmod -R u+w "$tmp/save/$target"
      cp -R "$tmp/save/$target/." "$out/"
    done
    cp "$(go env GOROOT)/LICENSE" "$out/go/LICENSE"
    ;;
  *)
    die "usage: scripts/licenses.sh check | save <dir>"
    ;;
esac
