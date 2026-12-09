#!/usr/bin/env bash
# Holds docs/llms.txt to the docs' sidebar. llms.txt is the page list an agent reads in place of
# mdBook's sidebar, which the browser draws from toc.js and an agent fetching the HTML never sees,
# so a chapter missing from it is a chapter such a reader cannot find. It lists the chapters of
# SUMMARY.md, each as its built .html, in the sidebar's order. docs.sh runs it over this
# repository; selftest.sh runs it over a fixture.
#
#   ./systest/llms-txt.sh                         # docs/SUMMARY.md and docs/llms.txt
#   ./systest/llms-txt.sh <SUMMARY.md> <llms.txt>
set -euo pipefail

cd "$(dirname "$0")/.."
prog="llms-txt"
# shellcheck source=systest/lib.sh
. systest/lib.sh

need grep sed diff
summary="${1:-docs/SUMMARY.md}"
llms="${2:-docs/llms.txt}"
[ -f "$summary" ] || die "$summary not found"
[ -f "$llms" ] || die "$llms not found"

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

# targets <file>: the targets of its markdown links, one per line, in order.
targets() { grep -o '](\([^)]*\))' "$1" | sed -e 's/^](//' -e 's/)$//'; }

# A chapter is built as its .html, and the introduction, README.md, as index.html.
targets "$summary" | sed -e 's/\.md$/.html/' -e 's/^README\.html$/index.html/' >"$tmp/want"
targets "$llms" >"$tmp/got"

step "$llms lists every chapter of $summary, in order"
if diff "$tmp/want" "$tmp/got" >"$tmp/diff"; then
  ok "$(wc -l <"$tmp/want") chapters"
else
  bad "$llms does not list the chapters of $summary in order (< a chapter it lacks, > a link that is no chapter):"
  sed 's/^/        /' "$tmp/diff" >&2
fi
finish
