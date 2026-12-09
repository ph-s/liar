#!/usr/bin/env bash
# Rewrites versions.env to the latest release of each tool it pins: the version, and for a
# release binary the SHA-256 of the artifact scripts/install-tool.sh downloads, for both
# arches. Dependabot cannot read versions.env, so this is what proposes its bumps: the tools
# workflow runs it weekly and opens a pull request, and `just bump-tools` runs it by hand.
#
#   scripts/bump-tools.sh              # every tool
#   scripts/bump-tools.sh just gopls   # these
#
# A release younger than COOLDOWN_DAYS (7, what dependabot.yml waits for everything else) is
# left for a later run: a compromised release is usually pulled within days.
#
# Each artifact is downloaded and hashed, never run. Where GitHub records a digest for the
# asset, the hash must match it, so one hash comes from two requests and not from one
# download alone. A Go tool has no hash: `go install pkg@version` is verified against the Go
# checksum database.
#
# GH_TOKEN, when set, signs the requests to GitHub's API, which allows an unsigned caller 60
# an hour.
set -euo pipefail

cd "$(dirname "$0")/.."
env_file=versions.env
cooldown_days="${COOLDOWN_DAYS:-7}"

die() {
  echo "bump-tools: $*" >&2
  exit 1
}

for tool in curl jq go sha256sum sort date; do
  command -v "$tool" >/dev/null 2>&1 || die "$tool not found on PATH"
done

# The Go tools, by the variable that pins each: the module whose releases are its versions.
# The package each is installed from is named where it is installed.
declare -A go_modules=(
  [GOLANGCI_LINT]=github.com/golangci/golangci-lint/v2
  [GOVULNCHECK]=golang.org/x/vuln
  [GOPLS]=golang.org/x/tools/gopls
  [GOIMPORTS]=golang.org/x/tools
  [DLV]=github.com/go-delve/delve
  [JSONNET_LANGUAGE_SERVER]=github.com/grafana/jsonnet-language-server
  [JSONNET_DEBUGGER]=github.com/grafana/jsonnet-debugger
  [GO_LICENSES]=github.com/google/go-licenses/v2
)

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

# pinned <KEY>: the value versions.env gives KEY, empty when it has none.
pinned() { sed -n "s/^$1=//p" "$env_file"; }

# pin <KEY> <value>: rewrites KEY's line. The file is written through, not replaced, so it
# keeps its mode.
pin() {
  grep -q "^$1=" "$env_file" || die "$env_file has no $1"
  sed "s|^$1=.*|$1=$2|" "$env_file" >"$tmp/env"
  cat "$tmp/env" >"$env_file"
}

# newer <a> <b>: whether version a sorts after b.
newer() { [ "$1" != "$2" ] && [ "$(printf '%s\n%s\n' "$1" "$2" | sort -V | tail -n1)" = "$1" ]; }

# settled <RFC 3339 time>: whether a release published then is past the cooldown.
settled() {
  local age=$((($(date +%s) - $(date -d "$1" +%s)) / 86400))
  [ "$age" -ge "$cooldown_days" ]
}

# github <path>: a GET of GitHub's API.
github() {
  local auth=()
  [ -z "${GH_TOKEN:-}" ] || auth=(-H "Authorization: Bearer $GH_TOKEN")
  curl -fsSL --proto '=https' --retry 3 -H 'Accept: application/vnd.github+json' "${auth[@]}" \
    "https://api.github.com/$1"
}

# bump_go <VAR>: a tool installed with go install, pinned as <VAR>_VERSION.
bump_go() {
  local var=$1 mod=${go_modules[$1]} have latest when
  have="$(pinned "${var}_VERSION")"
  # Outside the repository, so the query is not read against liar's own go.mod.
  (cd "$tmp" && go list -m -json "$mod@latest") >"$tmp/mod.json"
  latest="$(jq -r '.Version | ltrimstr("v")' "$tmp/mod.json")"
  when="$(jq -r .Time "$tmp/mod.json")"
  decide "$var" "$have" "$latest" "$when" || return 0
  pin "${var}_VERSION" "$latest"
}

# bump_release <tool>: a release binary, pinned as <TOOL>_VERSION with a hash for each arch.
bump_release() {
  local tool=$1 var have url repo latest when arch asset recorded sum
  var="$(echo "$tool" | tr '[:lower:]' '[:upper:]')"
  have="$(pinned "${var}_VERSION")"
  url="$(TARGETARCH=amd64 scripts/install-tool.sh --url "$tool")"
  repo="$(echo "$url" | sed -n 's|^https://github.com/\([^/]*/[^/]*\)/releases/download/.*|\1|p')"
  [ -n "$repo" ] || die "$tool: $url is not a GitHub release artifact"
  github "repos/$repo/releases/latest" >"$tmp/release.json"
  latest="$(jq -r '.tag_name | ltrimstr("v")' "$tmp/release.json")"
  when="$(jq -r .published_at "$tmp/release.json")"
  decide "$var" "$have" "$latest" "$when" || return 0

  # Every hash is in hand before a line is written: a release that lacks one arch's artifact
  # leaves the pin as it was.
  local sums=()
  for arch in amd64 arm64; do
    # install-tool.sh spells each address with the pinned version, which is the only part of
    # it a release changes.
    url="$(TARGETARCH=$arch scripts/install-tool.sh --url "$tool")"
    url="${url//$have/$latest}"
    asset="${url##*/}"
    curl -fsSL --proto '=https' --retry 3 -o "$tmp/$asset" "$url" || die "$tool $latest ($arch): no artifact at $url"
    sum="$(sha256sum "$tmp/$asset" | cut -d' ' -f1)"
    recorded="$(jq -r --arg n "$asset" '.assets[] | select(.name == $n) | .digest // "" | ltrimstr("sha256:")' "$tmp/release.json")"
    [ -z "$recorded" ] || [ "$recorded" = "$sum" ] ||
      die "$tool $latest ($arch): downloaded $asset hashes to $sum, and GitHub records $recorded"
    sums+=("$sum")
    rm -f "$tmp/$asset"
  done
  pin "${var}_VERSION" "$latest"
  pin "SHA256_${var}_amd64" "${sums[0]}"
  pin "SHA256_${var}_arm64" "${sums[1]}"
}

# decide <VAR> <pinned> <latest> <published>: prints the tool's line of the report, and
# returns whether the pin moves.
decide() {
  local var=$1 have=$2 latest=$3 when=$4
  [ -n "$have" ] || die "$env_file has no ${var}_VERSION"
  [[ $latest =~ ^[0-9]+(\.[0-9]+)+$ ]] || die "$var: the latest release is '$latest', which is not a version"
  if ! newer "$latest" "$have"; then
    printf '%-24s %-10s current\n' "$var" "$have"
    return 1
  fi
  if ! settled "$when"; then
    printf '%-24s %-10s %s is out, and younger than %s days: left for a later run\n' "$var" "$have" "$latest" "$cooldown_days"
    return 1
  fi
  printf '%-24s %-10s -> %s\n' "$var" "$have" "$latest"
}

# Every tool is a <VAR>_VERSION line, taken in the file's order. One with a hash beside it is
# a release binary; the others are the Go tools above.
mapfile -t pins < <(sed -n 's/^\([A-Z_]*\)_VERSION=.*/\1/p' "$env_file")

[ $# -gt 0 ] || set -- "${pins[@]}"
for name in "$@"; do
  var="$(echo "$name" | tr '[:lower:]-' '[:upper:]_')"
  if [ -n "${go_modules[$var]:-}" ]; then
    bump_go "$var"
  elif [ -n "$(pinned "SHA256_${var}_amd64")" ]; then
    bump_release "$(echo "$var" | tr '[:upper:]_' '[:lower:]-')"
  else
    die "$name is not a tool $env_file pins"
  fi
done
