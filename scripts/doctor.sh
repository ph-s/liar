#!/usr/bin/env bash
# Reports every tool's installed version against versions.env, one line each. Exits nonzero
# only if a required tool (go, just) is missing or older than its pin; the others are
# reported, never fatal.
#
# No -e: a missing tool fails its pipeline, and that is a line of the report, not an abort.
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
# shellcheck source=/dev/null
. ./versions.env

fail=0

semver() { grep -oE '[0-9]+\.[0-9]+(\.[0-9]+)?' | head -n1; }

# A Go tool's version is its main module's, which the binary records.
gomod() {
  local bin
  bin="$(command -v "$1")" || return 0
  go version -m "$bin" 2>/dev/null | awk '$1 == "mod" { sub(/^v/, "", $3); print $3 }'
}

older() { [[ $1 != "$2" && "$(printf '%s\n%s\n' "$1" "$2" | sort -V | head -n1)" == "$1" ]]; }

# report <tool> <required|optional> <installed> <pinned>
report() {
  local tool=$1 need=$2 have=$3 want=$4 status
  if [[ -z $have ]]; then
    status="missing"
  elif [[ -z $want ]]; then
    status="ok (not pinned)"
  elif [[ $have == "$want" ]]; then
    status="ok"
  elif older "$have" "$want"; then
    status="older than $want"
  else
    status="newer than $want"
  fi
  if [[ $need == required && (-z $have || $status == older*) ]]; then
    fail=1
    status="$status (required)"
  fi
  printf '%-24s %-10s %s\n' "$tool" "${have:--}" "$status"
}

# go.mod's go line is a floor, not a pin: any newer toolchain is fine.
gomin="$(awk '$1 == "go" { print $2 }' go.mod)"
have="$(go env GOVERSION 2>/dev/null | sed 's/^go//')"
if [[ -n $have ]] && ! older "$have" "$gomin"; then
  printf '%-24s %-10s %s\n' go "$have" "ok (go.mod needs >= $gomin)"
else
  report go required "$have" "$gomin"
fi
report just required "$(just --version 2>/dev/null | semver)" "$JUST_VERSION"

report golangci-lint optional "$(gomod golangci-lint)" "$GOLANGCI_LINT_VERSION"
report govulncheck optional "$(gomod govulncheck)" "$GOVULNCHECK_VERSION"
report gopls optional "$(gomod gopls)" "$GOPLS_VERSION"
report goimports optional "$(gomod goimports)" "$GOIMPORTS_VERSION"
report dlv optional "$(gomod dlv)" "$DLV_VERSION"
report jsonnet-language-server optional "$(gomod jsonnet-language-server)" "$JSONNET_LANGUAGE_SERVER_VERSION"
report jsonnet-debugger optional "$(gomod jsonnet-debugger)" "$JSONNET_DEBUGGER_VERSION"

report hurl optional "$(hurl --version 2>/dev/null | semver)" "$HURL_VERSION"
report mdbook optional "$(mdbook --version 2>/dev/null | semver)" "$MDBOOK_VERSION"
report shellcheck optional "$(shellcheck --version 2>/dev/null | semver)" "$SHELLCHECK_VERSION"
report shfmt optional "$(shfmt --version 2>/dev/null | semver)" "$SHFMT_VERSION"
report actionlint optional "$(actionlint --version 2>/dev/null | semver)" "$ACTIONLINT_VERSION"
report zizmor optional "$(zizmor --version 2>/dev/null | semver)" "$ZIZMOR_VERSION"
report gitleaks optional "$(gitleaks version 2>/dev/null | semver)" "$GITLEAKS_VERSION"
report goreleaser optional "$(goreleaser --version 2>/dev/null | grep GitVersion | semver)" "$GORELEASER_VERSION"
report syft optional "$(syft version 2>/dev/null | grep '^Version:' | semver)" "$SYFT_VERSION"

# Unpinned: the system tests take them from the system.
report jq optional "$(jq --version 2>/dev/null | semver)" ""
report curl optional "$(curl --version 2>/dev/null | semver)" ""
report patch optional "$(patch --version 2>/dev/null | semver)" ""
report strace optional "$(strace -V 2>/dev/null | semver)" ""

if [[ $fail -ne 0 ]]; then
  echo "doctor: a required tool is missing or too old" >&2
  exit 1
fi
