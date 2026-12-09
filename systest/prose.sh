#!/usr/bin/env bash
# Holds the text that people and agents read to two rules: no em dash, and none of a short list
# of words that mark text as machine-written. Code is not prose for the word list: a fenced block,
# an inline code span and a file that is code are skipped there, so a page can still show what a
# command printed, and a comment can name a word the list forbids. The em dash is held everywhere
# a person reads it, so a second step reads the CLI's help (cmd/liar/testdata/help) and every Go,
# shell, Jsonnet, Hurl, YAML, CSS and JavaScript file, comments and strings alike. docs.sh runs it
# over this repository; selftest.sh runs it over a fixture tree.
#
#   ./systest/prose.sh                     # this repository
#   ./systest/prose.sh <root>              # another tree laid out like it
#   ./systest/prose.sh <root> <path>...    # the prose at those paths in <root>, and its code
set -euo pipefail

cd "$(dirname "$0")/.."
prog=prose
# shellcheck source=systest/lib.sh
. systest/lib.sh

need grep find awk sort comm sed tr
root="${1:-.}"
cd "$root"
shift || true
# The prose of this repository, unless the caller names other paths.
paths=(docs site skill plugin examples .github/ISSUE_TEMPLATE .github/PULL_REQUEST_TEMPLATE.md
  README.md CONTRIBUTING.md SECURITY.md CODE_OF_CONDUCT.md TRADEMARK.md)
[ "$#" -eq 0 ] || paths=("$@")

# The em dash as bytes, so this file holds none itself and no locale changes what matches.
DASH="$(printf '\342\200\224')"

# The words, each almost never the right one in technical prose. A word that has a plain
# meaning here, such as "underscore" for the character, is left to the reviewer instead.
WORDS='delve[sd]?|delving|seamless(ly)?|leverag(e|es|ed|ing)|robust(ly|ness)?|crucial(ly)?|pivotal|tapestry|testament|showcas(e|es|ed|ing)|utiliz(e|es|ed|ing|ation)|meticulous(ly)?|worth noting'

# files: the prose this holds, as paths relative to the root.
files() {
  local p
  for p in "${paths[@]}"; do
    [ -e "$p" ] || continue
    find "$p" -type f \( -name '*.md' -o -name '*.txt' -o -name '*.jsonnet' -o -name '*.libsonnet' \
      -o -name '*.yml' -o -name '*.html' \)
  done | sort
}

# prose <file>: "<line>\t<text>" for each line outside a fence, with inline code spans removed.
prose() {
  case "$1" in
    *.md)
      awk "$FENCE_AWK"'
      FNR == 1 { infence = 0 }
      fence($0) { next }
      infence { next }
      { t = $0; gsub(/`[^`]*`/, "", t); print FNR "\t" t }' "$1"
      ;;
    # The landing page: what a <pre> or a <code> holds is code, as a fence and a span are in
    # markdown, and a tag is markup.
    *.html)
      awk '
      inpre { if (index($0, "</pre>")) inpre = 0; next }
      /<pre[ >]/ { if (!index($0, "</pre>")) inpre = 1; next }
      { t = $0; gsub(/<code[^>]*>[^<]*<\/code>/, "", t); gsub(/<[^>]*>/, "", t); print FNR "\t" t }' "$1"
      ;;
    *) awk '{ t = $0; gsub(/`[^`]*`/, "", t); print FNR "\t" t }' "$1" ;;
  esac
}

step "no em dash and no listed word in prose"
n=0
dashes=0
words=0
while IFS= read -r f; do
  n=$((n + 1))
  text="$(prose "$f")"
  while IFS=$'\t' read -r line _; do
    bad "$f:$line: an em dash; use a colon, a comma, parentheses or a full stop"
    dashes=$((dashes + 1))
  done < <(awk -v d="$DASH" 'index($0, d)' <<<"$text")
  while IFS=$'\t' read -r line rest; do
    w="$(grep -oiP "\\b($WORDS)\\b" <<<"$rest" | head -n 1)"
    bad "$f:$line: \"$w\" reads as machine-written; say what is meant plainly"
    words=$((words + 1))
  done < <(grep -iP "^\\d+\\t.*\\b($WORDS)\\b" <<<"$text" || true)
done < <(files)
[ "$dashes$words" = 00 ] && ok "$n files, no em dash and no listed word"

# code_files: what the first step does not read, as paths relative to the root. In a checkout,
# what git tracks, so a scratch tree or a build output is never read; in a tree laid out like it
# without git, what find sees. A symbolic link to a folder is not a file and is skipped.
code_files() {
  local all
  if [ -e .git ]; then
    all="$(git ls-files -z | tr '\0' '\n')"
  else
    all="$(find . -type f -not -path './.git/*' | sed 's|^\./||')"
  fi
  grep -E '^cmd/liar/testdata/help/[^/]+$|(\.(go|sh|jsonnet|libsonnet|hurl|ya?ml|css|js|just)|(^|/)justfile)$' <<<"$all" |
    sort | comm -23 - <(files) |
    while IFS= read -r f; do [ -f "$f" ] && echo "$f"; done
}

step "no em dash in the CLI's help or in code"
n=0
dashes=0
while IFS= read -r f; do
  n=$((n + 1))
  while IFS=: read -r line _; do
    bad "$f:$line: an em dash; use a colon, a comma, parentheses or a full stop"
    dashes=$((dashes + 1))
  done < <(grep -nF -- "$DASH" "$f" || true)
done < <(code_files)
[ "$dashes" = 0 ] && ok "$n files, no em dash"
finish
