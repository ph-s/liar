#!/usr/bin/env bash
# Holds every file of this repository to what a public repository may hold. It cites no decision
# ID, since the records the IDs name are not published: a comment or a page states the reason an
# ID stood for. It names no path of the private repository liar is developed from, and neither
# that repository nor its launch plan: a public file that points there sends a reader to a 404.
# And it holds what the documents say twice to its one source: the Go version a page asks for to
# go.mod. selftest.sh runs it over fixture trees.
#
#   ./systest/public-text.sh           # this repository
#   ./systest/public-text.sh <root>    # another tree laid out like it
#
# The two files that name the patterns on purpose, this one and selftest.sh, are not read.
set -euo pipefail

cd "$(dirname "$0")/.."
prog=public-text
# shellcheck source=systest/lib.sh
. systest/lib.sh

need grep find git
root="${1:-.}"
cd "$root"

# Every file of the tree: what git tracks or would track in a checkout, every file in a tree
# without git.
tree_files() {
  if [ "$(git rev-parse --show-toplevel 2>/dev/null)" = "$PWD" ]; then
    git ls-files --cached --others --exclude-standard
  else
    find . -type f ! -path './.git/*' | sed 's|^\./||'
  fi | grep -vxE 'systest/(public-text|selftest)\.sh' | while IFS= read -r f; do
    [ -f "$f" ] && [ ! -L "$f" ] && printf '%s\n' "$f"
  done
}
mapfile -t all < <(tree_files)

step "no decision ID in any file"
found=0
while IFS= read -r hit; do
  bad "$hit: cites a decision ID; state the reason it stood for"
  found=$((found + 1))
done < <([ "${#all[@]}" -eq 0 ] || grep -InE '\bD[0-9]{3}\b' "${all[@]}" /dev/null || true)
[ "$found" = 0 ] && ok "${#all[@]} files"

# The private repository's folders as a path, at the start of one or after ../ (a URL's path is
# preceded by a / and is not one): learn/ and the folders of its docs/ that this repository's
# docs/ does not have. Its documents by name, its development container and editor settings, its
# name and its launch plan.
PRIVATE='(^|[^A-Za-z0-9_./-])(\.\./)*(learn|docs/(adr|business|research|assets))/|\b(PRD|GLOSSARY|GO-STYLE|WRITING|BACKLOG|DESIGN|AGENTS)\.md|\.devcontainer/|\.vscode/|LAUNCH|liar-dev|liar-business'
step "no file names what is not public: a path into learn/ or docs/adr/, business/, research/ or assets/, a document of the private repository, its .devcontainer/ or .vscode/, the launch plan or the repository"
found=0
while IFS= read -r hit; do
  bad "$hit"
  found=$((found + 1))
done < <([ "${#all[@]}" -eq 0 ] || grep -InE "$PRIVATE" "${all[@]}" /dev/null || true)
[ "$found" = 0 ] && ok "${#all[@]} files"

# The Go a reader needs is go.mod's `go` line, and each page that asks for it says the number
# again. A bump that changes one and not the others sends a reader to install a Go the build
# then refuses. Only a requirement is read ("Go 1.2.3 or later", "Go 1.2.3+").
step "the Go version a page asks for is the one go.mod requires"
mapfile -t pages < <(printf '%s\n' "${all[@]}" | grep -E '\.md$' || true)
found=0
asks=0
gomin="$([ -f go.mod ] && awk '$1 == "go" { print $2 }' go.mod || true)"
while IFS=: read -r file line version; do
  asks=$((asks + 1))
  [ "$version" = "$gomin" ] && continue
  bad "$file:$line: asks for Go $version, and go.mod requires $gomin"
  found=$((found + 1))
done < <(
  [ -z "$gomin" ] || [ "${#pages[@]}" -eq 0 ] ||
    grep -InoE '\bGo [0-9]+(\.[0-9]+)+( or later|\+)' "${pages[@]}" /dev/null |
    sed -E 's/Go ([0-9.]+)( or later|\+)$/\1/' || true
)
[ "$found" = 0 ] && ok "$asks pages ask for Go ${gomin:-(no go.mod here)}"

finish
