#!/bin/sh
# Installs one pinned release binary: install-tool.sh <tool> [dest]
# Or prints where it would download it from: install-tool.sh --url <tool>
#
# The version and the artifact's SHA-256 come from versions.env at the repository root.
# The download is checked against that hash before anything is installed, and a mismatch,
# a missing hash or an unknown arch is a hard failure. dest defaults to /usr/local/bin.
# The arch is TARGETARCH (amd64 or arm64, as docker build sets it), else uname -m.
#
# --url installs nothing: it is how scripts/bump-tools.sh learns each artifact's address, so
# the addresses are written once, here.
#
# Go tools are not installed here: `go install pkg@version` is already pinned and verified
# against the Go checksum database.
set -eu

usage() {
  echo "usage: $0 <tool> [dest]" >&2
  echo "       $0 --url <tool>" >&2
  echo "tools: actionlint gitleaks goreleaser hurl just mdbook shellcheck shfmt syft zizmor" >&2
  exit 2
}

die() {
  echo "install-tool: $*" >&2
  exit 1
}

[ $# -ge 1 ] && [ $# -le 2 ] || usage
print_url=0
if [ "$1" = --url ]; then
  [ $# -eq 2 ] || usage
  print_url=1
  shift
fi
tool=$1
dest=${2:-/usr/local/bin}

root=$(cd "$(dirname "$0")/.." && pwd)
# shellcheck source=/dev/null
. "$root/versions.env"

[ "$(uname -s)" = Linux ] || die "only Linux release artifacts are pinned, not $(uname -s)"

arch=${TARGETARCH:-$(uname -m)}
case $arch in
  amd64 | x86_64) arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *) die "no pinned artifact for arch '$arch' (want amd64 or arm64)" ;;
esac

# Each project names its arches its own way: gnu as in Rust's target triples, go as
# GOARCH, and two projects that mix their own.
case $arch in
  amd64) gnu=x86_64 go=amd64 gitleaks=x64 goreleaser=x86_64 ;;
  arm64) gnu=aarch64 go=arm64 gitleaks=arm64 goreleaser=arm64 ;;
esac

# url: the artifact. member: the binary's path inside the archive, empty when the
# artifact is the binary itself.
case $tool in
  actionlint)
    v=$ACTIONLINT_VERSION
    url=https://github.com/rhysd/actionlint/releases/download/v$v/actionlint_${v}_linux_$go.tar.gz
    member=actionlint
    ;;
  gitleaks)
    v=$GITLEAKS_VERSION
    url=https://github.com/gitleaks/gitleaks/releases/download/v$v/gitleaks_${v}_linux_$gitleaks.tar.gz
    member=gitleaks
    ;;
  goreleaser)
    v=$GORELEASER_VERSION
    url=https://github.com/goreleaser/goreleaser/releases/download/v$v/goreleaser_Linux_$goreleaser.tar.gz
    member=goreleaser
    ;;
  hurl)
    v=$HURL_VERSION
    url=https://github.com/Orange-OpenSource/hurl/releases/download/$v/hurl-$v-$gnu-unknown-linux-gnu.tar.gz
    member=hurl-$v-$gnu-unknown-linux-gnu/bin/hurl
    ;;
  just)
    v=$JUST_VERSION
    url=https://github.com/casey/just/releases/download/$v/just-$v-$gnu-unknown-linux-musl.tar.gz
    member=just
    ;;
  mdbook)
    v=$MDBOOK_VERSION
    url=https://github.com/rust-lang/mdBook/releases/download/v$v/mdbook-v$v-$gnu-unknown-linux-musl.tar.gz
    member=mdbook
    ;;
  shellcheck)
    v=$SHELLCHECK_VERSION
    url=https://github.com/koalaman/shellcheck/releases/download/v$v/shellcheck-v$v.linux.$gnu.tar.gz
    member=shellcheck-v$v/shellcheck
    ;;
  shfmt)
    v=$SHFMT_VERSION
    url=https://github.com/mvdan/sh/releases/download/v$v/shfmt_v${v}_linux_$go
    member=
    ;;
  syft)
    v=$SYFT_VERSION
    url=https://github.com/anchore/syft/releases/download/v$v/syft_${v}_linux_$go.tar.gz
    member=syft
    ;;
  zizmor)
    v=$ZIZMOR_VERSION
    url=https://github.com/zizmorcore/zizmor/releases/download/v$v/zizmor-$gnu-unknown-linux-gnu.tar.gz
    member=zizmor
    ;;
  *) usage ;;
esac

if [ "$print_url" = 1 ]; then
  echo "$url"
  exit 0
fi

key=SHA256_$(echo "$tool" | tr '[:lower:]' '[:upper:]')_$arch
eval "sum=\${$key:-}"
[ -n "$sum" ] || die "versions.env has no $key"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

artifact=$tmp/${url##*/}
echo "install-tool: $tool $v ($arch) from $url" >&2
curl -fsSL --proto '=https' --retry 3 -o "$artifact" "$url"
printf '%s  %s\n' "$sum" "$artifact" | sha256sum -c --quiet - ||
  die "$tool $v ($arch): checksum mismatch, want $sum ($key in versions.env)"

if [ -n "$member" ]; then
  tar -xzf "$artifact" -C "$tmp" "$member"
  bin=$tmp/$member
else
  bin=$artifact
fi
mkdir -p "$dest"
install -m 0755 "$bin" "$dest/$tool"
echo "install-tool: installed $dest/$tool" >&2
