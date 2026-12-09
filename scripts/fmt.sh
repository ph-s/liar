#!/usr/bin/env bash
# Formats every Go and Jsonnet file in the repository.
#
#   scripts/fmt.sh            # rewrite them in place
#   scripts/fmt.sh --check    # list the ones that need it and fail; write nothing
set -euo pipefail
cd "$(dirname "$0")/.."

# Tracked and untracked-but-not-ignored files matching the patterns, NUL-separated. Ignored
# files (build output, other checkouts under .claude/worktrees) are skipped, and so is a file
# deleted from the working tree but still in the index.
files() {
  git ls-files -z --cached --others --exclude-standard -- "$@" |
    while IFS= read -r -d '' f; do
      if [[ -e $f ]]; then printf '%s\0' "$f"; fi
    done
}

case "${1:-}" in
  "")
    files '*.go' | xargs -0r gofmt -l -w
    files '*.jsonnet' '*.libsonnet' | xargs -0r go tool jsonnetfmt -i
    ;;
  --check)
    out="$(files '*.go' | xargs -0r gofmt -l)"
    if [[ -n $out ]]; then
      echo "gofmt: not formatted (run 'just fmt'):" >&2
      echo "$out" >&2
      exit 1
    fi
    files '*.jsonnet' '*.libsonnet' | xargs -0r go tool jsonnetfmt --test ||
      {
        echo "jsonnetfmt: the files above are not formatted (run 'just fmt')" >&2
        exit 1
      }
    ;;
  *)
    echo "usage: $0 [--check]" >&2
    exit 2
    ;;
esac
