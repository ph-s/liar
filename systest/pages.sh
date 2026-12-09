#!/usr/bin/env bash
# System tests for the tree GitHub Pages serves, which `just site` assembles in dist/pages: the
# landing page and the talk at its root, the docs under docs/. docs-built.sh has already checked the
# docs on its own, so this reads the root: that every link the pages have into the docs reaches a
# page and an #anchor that the built docs have, that the pages load nothing from another site, as
# docs/privacy.md promises of the docs and the pages alike, and that each keeps to its size.
#
#   ./systest/pages.sh                 # dist/pages
#   ./systest/pages.sh path/to/tree
set -euo pipefail

cd "$(dirname "$0")/.."
prog=pages
# shellcheck source=systest/lib.sh
. systest/lib.sh

OUT="${1:-dist/pages}"
# What a first visit fetches: the page, its stylesheet, its script and the artwork it shows, which
# is the dark files only, since the page is dark only. A
# budget, not a measurement: a change that needs more says so here, where a reviewer sees it.
# Raised from 100 kB for the agent's demo: a whole route file the agent edits, so the page shows
# the rule it wrote where the import left a TODO, and a comment on every block. Raised from 112 kB
# for a third demo beside the first two, each a whole mock that does what a real API does (a
# business rule, a thousand seeded records, a delay and a failure on cue), and the twin lockup the
# header shows under the pointer. Gzipped, the page is about 31 kB.
BUDGET=$((120 * 1024))
# The talk, present.html, loads the landing page's whole stylesheet and script, and holds copies of
# five of its demos and of its integrations, as well as its own stylesheet and script. The largest
# copy is the agent's demo, which the slide on the import needs whole so that its transcripts run:
# about 12 kB, and 3 kB more for the files the import slide shows whole. Its logo is the still
# lockup and the twin, 3 kB more than the glimpse, so that the horns come when the presenter
# clicks. The talk measured 134 kB when this was set.
TALK_BUDGET=$((136 * 1024))

need awk grep sed find realpath stat
[ -f "$OUT/index.html" ] || die "$OUT/index.html not found; run 'just site' first"
OUT_ABS="$(realpath -m -- "$OUT")"

step "every link on the pages at the root reaches a file and an #anchor in the site"
checked=0
broken=0
for file in "$OUT_ABS"/*.html; do
  [ "$(basename "$file")" = 404.html ] && continue # the docs' own page, which docs-built.sh read
  while IFS=$'\t' read -r line href; do
    case "$href" in "" | http://* | https://* | mailto:*) continue ;; esac
    checked=$((checked + 1))
    path="${href%%#*}"
    anchor=""
    case "$href" in *'#'*) anchor="${href#*#}" ;; esac
    target="$file"
    if [ -n "$path" ]; then
      target="$(realpath -m -- "$(dirname "$file")/$path")"
      [ -d "$target" ] && target="$target/index.html"
    fi
    if [ ! -f "$target" ]; then
      bad "$(basename "$file"):$line: $href: ${target#"$OUT_ABS"/} is not in the site"
      broken=$((broken + 1))
    elif [ -n "$anchor" ] && ! ids "$target" | grep -qxF -- "$anchor"; then
      bad "$(basename "$file"):$line: $href: ${target#"$OUT_ABS"/} has no #$anchor"
      broken=$((broken + 1))
    fi
  done < <(hrefs "$file")
done
[ "$broken" = 0 ] && ok "$checked links and sources"

step "the pages at the root load nothing from another site"
loads=0
for file in "$OUT_ABS"/*.html "$OUT_ABS"/*.css; do
  [ -f "$file" ] || continue
  while IFS=: read -r line what; do
    bad "$(basename "$file"):$line: fetched from another site on load: $what"
    loads=$((loads + 1))
  done < <(grep -noE 'src="(https?:)?//[^"]*"|srcset="(https?:)?//[^"]*"|<link[^>]*href="(https?:)?//[^"]*"|url\(["'\'']?(https?:)?//[^)]*\)|@import[^;]*(https?:)?//[^;]*' "$file" || true)
done
[ "$loads" = 0 ] && ok "nothing fetched from another site"

# budget <page> <bytes> <file>...: the page and the files it loads keep to the budget.
budget() {
  local page="$1" limit="$2" f total=0
  shift 2
  for f in "$@"; do
    [ -f "$f" ] || continue
    total=$((total + $(stat -c %s "$f")))
  done
  if [ "$total" -le "$limit" ]; then
    ok "$page: $((total / 1024)) kB of $((limit / 1024)) kB"
  else
    bad "$page: $((total / 1024)) kB, over the budget of $((limit / 1024)) kB"
  fi
}

# The talk is counted on its own: a presenter opens it as a first visit, often on a venue's
# network. Each page's artwork is what it shows: the landing page has the glimpse, the talk the
# still lockup, since its horns wait for a click.
step "each page and what it loads keep to its budget"
budget index.html "$BUDGET" "$OUT_ABS"/index.html "$OUT_ABS"/site.css "$OUT_ABS"/site.js \
  "$OUT_ABS"/assets/favicon.svg "$OUT_ABS"/assets/lockup-glimpse-dark.svg "$OUT_ABS"/assets/lockup-twin-dark.svg
budget present.html "$TALK_BUDGET" "$OUT_ABS"/present.html "$OUT_ABS"/present.css "$OUT_ABS"/present.js \
  "$OUT_ABS"/site.css "$OUT_ABS"/site.js "$OUT_ABS"/assets/favicon.svg \
  "$OUT_ABS"/assets/lockup-dark.svg "$OUT_ABS"/assets/lockup-twin-dark.svg

step "Pages finds a 404 page at the root"
if [ -f "$OUT_ABS/404.html" ]; then ok "404.html"; else bad "no 404.html at the root"; fi

finish
