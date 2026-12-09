#!/usr/bin/env bash
# System tests for the landing page, site/index.html, and the talk, site/present.html. A terminal
# on a page that shows a command and what it printed is a claim about the binary, as a page of the
# docs is, so this runs the claim with the docs' own runner instead of a second one.
#
# A page marks what to run with docs.sh's markers, each an HTML comment on the line before a
# <pre><code> block, and starts a demo with a site:demo comment:
#
#   <!-- site:demo hello -->           the blocks after it, up to the next demo, run in one folder
#   <!-- liar:write liar.jsonnet -->   and the other markers docs.sh reads, as a page of the docs has them
#   <pre><code>...</code></pre>
#
# Each demo becomes a markdown page under dist/site-check/, named for its page and itself, its blocks fenced and their HTML
# entities read back into text, and every inline <code> span outside a block goes to one more page,
# so commands-exist.sh holds each command and flag the page names. docs.sh then runs them. A
# block that shows a "$ " command and has no marker fails here: a transcript the page shows is
# one that ran. Every absolute URL the page names is held to an allowlist of the project's own.
#
# The assembled site (links into the docs, what loads, the size) is pages.sh's.
#
#   ./systest/site.sh
#   LIAR=./liar ./systest/site.sh
set -euo pipefail

cd "$(dirname "$0")/.."
prog=site
# shellcheck source=systest/lib.sh
. systest/lib.sh

PAGES=(site/index.html site/present.html)
OUT=dist/site-check
# The project's own places. A page may link anything here; it loads from none of them, which
# pages.sh holds.
ALLOWED_URLS=(https://github.com/ph-s/liar https://liar.ph-s.ch/)

need awk grep
for PAGE in "${PAGES[@]}"; do
  [ -f "$PAGE" ] || die "$PAGE not found"
done
rm -rf "$OUT"
mkdir -p "$OUT"

step "the pages' demos become markdown pages that docs.sh runs"
for PAGE in "${PAGES[@]}"; do
  name="$(basename "$PAGE" .html)"
  inline="$OUT/$name-inline.md"
  if ! awk -v dir="$OUT" -v prefix="$name" -v inline="$inline" -v page="$PAGE" '
  function text(s) {
    gsub(/<[^>]*>/, "", s)
    gsub(/&lt;/, "<", s); gsub(/&gt;/, ">", s); gsub(/&quot;/, "\"", s); gsub(/&#39;/, "'\''", s)
    gsub(/&amp;/, "\\&", s)
    return s
  }
  function fail(msg) { printf "%s:%d: %s\n", page, FNR, msg > "/dev/stderr"; err = 1 }
  # body <line>: one line of a block. At </code> the block ends and its fence closes.
  function body(line) {
    if (index(line, "</code>")) {
      sub(/<\/code>.*$/, "", line)
      print text(line) > out
      print "```" > out
      inblock = 0
    } else {
      print text(line) > out
    }
  }
  BEGIN { printf "Extracted from %s by systest/site.sh: the inline code the page names.\n\n", page > inline }
  inblock { body($0); next }
  skippre { if (index($0, "</pre>")) skippre = 0; next }
  /^[ \t]*<!-- site:demo [a-z0-9-]+ -->[ \t]*$/ {
    if (pending) fail("a liar: marker has no block after it")
    name = $0; sub(/^[ \t]*<!-- site:demo /, "", name); sub(/ -->.*$/, "", name)
    out = dir "/" prefix "-" name ".md"
    demos++
    printf "Extracted from %s by systest/site.sh: the demo %s.\n\n", page, name > out
    next
  }
  /^[ \t]*<!-- liar:[a-z]+( [^>]*)? -->[ \t]*$/ {
    if (out == "") { fail("a liar: marker before the first site:demo"); next }
    if (pending) fail("a liar: marker has no block after it")
    m = $0; sub(/^[ \t]*/, "", m); sub(/[ \t]*$/, "", m)
    print "" > out
    print m > out
    kind = m; sub(/^<!-- liar:/, "", kind); sub(/[ -].*$/, "", kind)
    pending = (kind != "root" && kind != "stop" && kind != "after")
    next
  }
  pending && /<pre[ >]/ {
    pending = 0
    line = $0
    if (!match(line, /<code[^>]*>/)) { fail("a marked <pre> has no <code> on its first line"); next }
    print "```" > out
    inblock = 1
    body(substr(line, RSTART + RLENGTH))
    blocks++
    next
  }
  pending && NF { fail("a liar: marker is followed by something other than a <pre>"); pending = 0 }
  /<pre[ >]/ {
    first = $0; sub(/^.*<code[^>]*>/, "", first)
    if (first ~ /^\$ /) fail("a block shows a command, and no liar: marker runs it")
    if (!index($0, "</pre>")) skippre = 1
    next
  }
  {
    line = $0
    while (match(line, /<code>[^<]*<\/code>/)) {
      print "`" text(substr(line, RSTART + 6, RLENGTH - 13)) "`" > inline
      line = substr(line, RSTART + RLENGTH)
    }
  }
  END {
    if (pending) fail("a liar: marker has no block after it")
    if (demos == 0) fail("no site:demo comment, so nothing on the page runs")
    printf "%d demos, %d marked blocks\n", demos, blocks
    exit err
  }' "$PAGE" >"$OUT/$name-extract.out"; then
    bad "$PAGE: a marker or a block that site.sh cannot run, as said above"
  else
    ok "$PAGE: $(cat "$OUT/$name-extract.out")"
  fi
done

step "the demos run, and every command and flag the pages name exists (docs.sh)"
if ./systest/docs.sh "$OUT"/*.md >"$OUT/docs.out" 2>&1; then
  ok "$(grep -E 'blocks, .* commands' "$OUT/docs.out" | sed 's/^ *ok: //')"
else
  bad "docs.sh failed over the pages' demos (line numbers are in $OUT/*.md)"
  grep -E 'FAIL|^[-+@ ]' "$OUT/docs.out" | sed 's/^/     /' >&2
fi

step "every absolute URL on the pages is the project's own"
urls=0
off=0
while IFS=: read -r page line url; do
  urls=$((urls + 1))
  allowed=0
  for prefix in "${ALLOWED_URLS[@]}"; do
    case "$url" in "${prefix%/}" | "${prefix%/}"/*) allowed=1 ;; esac
  done
  [ "$allowed" = 1 ] && continue
  bad "$page:$line: $url is not on site.sh's allowlist"
  off=$((off + 1))
done < <(grep -HnoE 'https?://[^"'\''<> )]+' "${PAGES[@]}" || true)
[ "$off" = 0 ] && ok "$urls URLs"

finish
