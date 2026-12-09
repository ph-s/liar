#!/usr/bin/env bash
# Builds what GitHub Pages serves, in dist/pages: the landing page at the root, the docs of a
# release under docs/, and the docs of this checkout (main) under docs/dev/. Then checks the
# whole tree.
#
#   scripts/build-pages.sh            # no release yet: this checkout's docs under docs/ too
#   scripts/build-pages.sh v1.2.3     # the docs of the tag v1.2.3 under docs/
#
# BASE is where the site sits on its host: empty under the custom domain, /liar for a project
# site. The landing page is this checkout's, so a change to it is published without a release.
#
# The release's docs are built from a worktree of its tag, with that tag's own mdBook config and
# checks, and their links into the code point at the tag (DOCS_REF), so they show the code they
# describe.
set -euo pipefail

cd "$(dirname "$0")/.."

die() {
  echo "build-pages: $*" >&2
  exit 1
}

tag="${1:-}"
base="${BASE:-}"
just="${JUST:-just}"

tmp="$(mktemp -d)"
cleanup() {
  [ -z "$tag" ] || git worktree remove --force "$tmp/release" 2>/dev/null || true
  rm -rf "$tmp"
}
trap cleanup EXIT

# This checkout's docs, under docs/dev/.
MDBOOK_OUTPUT__HTML__SITE_URL="$base/docs/dev/" "$just" docs
mv dist/docs "$tmp/dev"

# The landing page and this checkout's docs under docs/, as `just site` checks them.
MDBOOK_OUTPUT__HTML__SITE_URL="$base/docs/" "$just" site

if [ -n "$tag" ]; then
  git rev-parse -q --verify "refs/tags/$tag" >/dev/null || die "no tag $tag in this clone"
  git worktree add --detach "$tmp/release" "$tag" >/dev/null
  (
    cd "$tmp/release"
    # docs-built.sh reads the site URL too, to resolve the absolute links of 404.html.
    export MDBOOK_OUTPUT__HTML__SITE_URL="$base/docs/"
    mdbook build docs
    DOCS_REF="$tag" ./systest/docs-built.sh dist/docs
  )
  rm -rf dist/pages/docs
  cp -R "$tmp/release/dist/docs" dist/pages/docs
  # Pages answers a missing path with the 404.html at the root, the released docs' one.
  cp dist/pages/docs/404.html dist/pages/404.html
fi

cp -R "$tmp/dev" dist/pages/docs/dev
# The landing page's links into the docs reach the released docs now: check them again.
./systest/pages.sh dist/pages
