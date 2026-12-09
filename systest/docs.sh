#!/usr/bin/env bash
# System tests for the documentation. A page that shows a command and what it printed is a
# claim about the binary; this runs the claim. Go tests cover liar itself and Hurl covers what
# it serves; this covers what the documentation says it does. It is this repository's runner
# and no part of the product.
#
# A page marks what to run with HTML comments, which GitHub does not show, each followed by
# one fenced block:
#
#   <!-- liar:root /home/you/blog -->   the path the page shows for its directory
#   <!-- liar:write path/to/file -->    the block is that file's content
#   <!-- liar:run -->                   "$ cmd" lines and the output that follows each
#   <!-- liar:serve -->                 "$ liar serve ..." and its start-up output
#   <!-- liar:stop -->                  stop the server (also at the end of the page)
#   <!-- liar:after other.md -->        run that page's blocks first, in this page's tree
#
# The blocks of a page run in order in one scratch directory that starts empty, or that holds
# what the page liar:after names left in it: a page that carries on from another, such as a guide
# after the learning page that imported its spec, runs on that page's files instead of a copy of
# them. Its root is that page's, and the other page's blocks are held to it there too. A block with
# no marker is never run. After the blocks, it checks every internal link and #anchor, that a
# URL is on an allowlist, and, through commands-exist.sh, that every command and flag a page
# names exists. A link to a file of this repository on GitHub, under REPO_URL/blob/main/ or
# /tree/main/, must name a file this checkout has, and a line or heading it has. Over the whole
# tree it also runs prose.sh.
#
#   ./systest/docs.sh                    # the links of the front page, the community files and the skill, then prose.sh
#   ./systest/docs.sh skill/SKILL.md     # run a page's blocks, then check its links
#   LIAR=./liar ./systest/docs.sh
#
# The options make it check pages that are not in this repository:
#
#   --root <dir>     read the pages, and resolve their links, from <dir> instead of this repository
#   --links          only check the links of the pages given: run no block, check no command
#   --allow <file>   also allow, on a page whose path matches a glob, a URL under a prefix: each
#                    line of <file> is "<glob> <prefix>", and a line that starts with # is skipped
#   --docs <dir>     hold a link under DOCS_URL to the docs whose source is <dir>, in place of
#                    this repository's docs/: it must name a page of it, and a heading that page has
set -euo pipefail

cd "$(dirname "$0")/.."
here="$PWD"
prog=docs
# shellcheck source=systest/lib.sh
. systest/lib.sh

# This repository on GitHub, whose files a page may link by URL, and the published docs.
REPO_URL=https://github.com/ph-s/liar
DOCS_URL=https://liar.ph-s.ch/docs
# The only places a page may send a reader that are not in this repository: the guides' own
# references, the versioning rules liar follows, the privacy page's policy of the host the docs are on, and the published docs,
# which the skill links because it is read outside the repository. The mock itself answers on a
# loopback address, so those are allowed too.
ALLOWED_URLS=(https://jsonnet.org https://json-schema.org https://semver.org https://github.com/grafana/jsonnet-language-server
  https://liar.ph-s.ch "$REPO_URL"
  https://docs.github.com/en/site-policy/privacy-policies)
LOOPBACK_URLS=(http://127.0.0.1 http://localhost 'http://[::1]' https://127.0.0.1 https://localhost 'https://[::1]')
# What the files at the repository root point to: the badges on the front page, the services
# behind them, the documentation of each tool the front page compares liar with, and the
# Contributor Covenant. A user's page may not send a reader to them.
ROOT_URLS=(https://img.shields.io https://pkg.go.dev
  https://scorecard.dev https://api.scorecard.dev https://github.com/typicode/json-server
  https://github.com/stoplightio/prism https://wiremock.org/docs https://mockoon.com/docs
  https://docs.imposter.sh https://mswjs.io/docs https://expressjs.com https://fastapi.tiangolo.com
  https://www.contributor-covenant.org https://github.com/mozilla/diversity https://www.conventionalcommits.org https://just.systems
  https://cli.github.com https://go.dev/dl https://docs.github.com)

root="$here"
links_only=0
allow_file=""
docs_src="$here/docs"
while [ "$#" -gt 0 ]; do
  case "$1" in
    --root) root="$(realpath "$2")" && shift 2 ;;
    --links) links_only=1 && shift ;;
    --allow) allow_file="$(realpath "$2")" && shift 2 ;;
    --docs) docs_src="$(realpath "$2")" && shift 2 ;;
    --*) die "unknown option $1" ;;
    *) break ;;
  esac
done

need curl awk sed diff patch timeout realpath jq
resolve_liar

# EXTRA_URLS: "<glob>\t<prefix>" for each line of the --allow file.
EXTRA_URLS=()
if [ -n "$allow_file" ]; then
  while read -r glob prefix _; do
    [[ -z "$glob" || "$glob" == '#'* ]] && continue
    EXTRA_URLS+=("$glob"$'\t'"$prefix")
  done <"$allow_file"
fi
cd "$root"

# pages are run and their commands checked; link_pages, a superset, have their links checked.
pages=()
link_pages=()
whole_tree=0
if [ "$#" -gt 0 ]; then
  for p in "$@"; do
    [ "$links_only" = 1 ] || pages+=("$p")
    link_pages+=("$p")
  done
else
  whole_tree=1
  # Their links are checked and nothing in them is run: the front page, the community files and
  # the skill, which ships in the binary.
  for p in README.md CONTRIBUTING.md SECURITY.md CODE_OF_CONDUCT.md TRADEMARK.md .github/PULL_REQUEST_TEMPLATE.md skill/*.md skill/reference/*.md; do
    [ -f "$p" ] && link_pages+=("$p")
  done
fi
[ "${#link_pages[@]}" -gt 0 ] || {
  echo "docs: no pages" >&2
  exit 1
}

scratch="$(mktemp -d)"
srv_pid=""
srv_port=0
project_path=""
stop_server() {
  if [ -n "$srv_pid" ]; then
    kill "$srv_pid" 2>/dev/null || true
    wait "$srv_pid" 2>/dev/null || true
    srv_pid=""
  fi
}
extra=()
cleanup() {
  stop_server
  rm -rf "$scratch"
  [ "${#extra[@]}" -eq 0 ] || rm -rf "${extra[@]}"
}
trap cleanup EXIT

# `liar` in a page's commands is the binary under test, whatever is on PATH.
bin="$scratch/bin"
mkdir -p "$bin"
ln -s "$LIAR" "$bin/liar"

# ────────────────────────────────────────────────────────────────────────────
# Blocks

# extract <page> <dir>: one file a marker in <dir>, numbered in page order. The first line
# of each is "<line>\t<argument>" and the rest is the fenced block's content.
extract() {
  awk -v out="$2" "$FENCE_AWK"'
  function emit(kind, arg, line, body,    f) {
    f = sprintf("%s/%03d.%s", out, ++n, kind)
    printf "%d\t%s\n%s", line, arg, body > f
    close(f)
  }
  FNR == 1 { infence = 0 }
  {
    ev = fence($0)
    if (ev == 1) { if (pending != "") { collect = 1; body = "" }; next }
    if (ev == 2) { if (collect) { emit(pending, parg, pline, body); pending = ""; collect = 0 }; next }
  }
  infence { if (collect) body = body $0 "\n"; next }
  /^<!-- liar:[a-z]+( .*)? -->[ ]*$/ {
    if (pending != "") { printf "%s:%d: a %s marker has no block after it\n", FILENAME, pline, pending; err = 1 }
    s = $0; sub(/^<!-- liar:/, "", s); sub(/ *-->[ ]*$/, "", s)
    kind = s; arg = ""
    if (index(s, " ")) { kind = substr(s, 1, index(s, " ") - 1); arg = substr(s, index(s, " ") + 1) }
    if (kind == "root" || kind == "stop" || kind == "after") { emit(kind, arg, FNR, ""); next }
    pending = kind; parg = arg; pline = FNR
    next
  }
  pending != "" && NF { printf "%s:%d: a %s marker is followed by text, not a block\n", FILENAME, pline, pending; err = 1; pending = "" }
  END { if (pending != "") { printf "%s:%d: a %s marker has no block after it\n", FILENAME, pline, pending; err = 1 }; exit err }
  ' "$1"
}

# norm <dir> <root> <port>: what a page shows and what ran are compared after these and no others.
norm() {
  local dir="$1" root="$2" port="$3"
  sed -e "s#$dir#$root#g" \
    -e "s#127\\.0\\.0\\.1:$port\$#127.0.0.1:8080#" \
    -e "s#127\\.0\\.0\\.1:$port\\([^0-9]\\)#127.0.0.1:8080\\1#g" \
    -e 's/\t/    /g' -e 's/[[:space:]]*$//' |
    awk '{ a[NR] = $0 } END { n = NR; while (n > 0 && a[n] == "") n--; for (i = 1; i <= n; i++) print a[i] }'
}

blocks_run=0
commands_run=0
files_written=0
servers_run=0

# compare <what> <expected-file> <actual-file>
compare() {
  if diff -u "$2" "$3" >"$scratch/diff" 2>&1; then
    return 0
  fi
  bad "$1"
  sed 's/^/        /' "$scratch/diff" >&2
  return 1
}

# project_dir <root>: sets project_path to a new directory whose absolute path is exactly as long as <root>, the
# path a page shows for its own. A Jsonnet error carries the length of the path in its
# columns (`<liar:routes>:2:16-81`), so a directory of another length would print numbers the
# page does not, and the page is held to what the binary printed, not to a rewrite of it. It
# cannot run in a command substitution: `extra`, which cleanup removes, would be lost with it.
project_dir() {
  local root="$1" leaf top n
  leaf="${root##*/}"
  n=$((${#root} - ${#leaf} - 1 - 5)) # "/tmp/" and the "/" before the leaf
  [ "$n" -ge 3 ] || {
    echo "the root '$root' is too short to give a scratch directory of its length" >&2
    return 1
  }
  top="$(mktemp -d "/tmp/$(printf 'X%.0s' $(seq 1 "$n"))")"
  top="$(cd "$top" && pwd -P)"
  extra+=("$top")
  mkdir "$top/$leaf"
  if [ "${#top}" -ne $((${#root} - ${#leaf} - 1)) ]; then
    echo "the scratch directory $top/$leaf is not as long as '$root'" >&2
    return 1
  fi
  project_path="$top/$leaf"
}

# root_of <page>: the path the page shows for its directory, empty when it names none.
root_of() {
  sed -n 's/^<!-- liar:root \(.*\) -->[ ]*$/\1/p' "$1" | head -n 1 || true
}

run_page() {
  local page="$1" dir root after="" prior=""
  root="$(root_of "$page")"
  after="$(sed -n 's/^<!-- liar:after \(.*\) -->[ ]*$/\1/p' "$page" | head -n 1 || true)"
  if [ -n "$after" ]; then
    prior="$(dirname "$page")/$after"
    if [ ! -f "$prior" ]; then
      bad "$page: liar:after names $after, which does not exist"
      return
    fi
    # One level only: the page named runs on its own blocks, not on a page it names in turn.
    if [ -n "$root" ] && [ "$root" != "$(root_of "$prior")" ]; then
      bad "$page: its root '$root' is not $after's root '$(root_of "$prior")'"
      return
    fi
    root="$(root_of "$prior")"
  fi
  [ -n "$root" ] || root="/home/you/project"
  if project_dir "$root"; then
    dir="$project_path"
  else
    bad "$page: no scratch directory for the root '$root'"
    return
  fi
  if [ -n "$prior" ]; then
    run_blocks "$prior" "$dir" "$root" || return
  fi
  run_blocks "$page" "$dir" "$root"
}

# run_blocks <page> <dir> <root>: the page's marked blocks, in order, in <dir>.
run_blocks() {
  local page="$1" dir="$2" root="$3" port=0 f kind line arg blocks
  blocks="$(mktemp -d "$scratch/blocks.XXXXXX")"
  if ! extract "$page" "$blocks"; then
    bad "$page: malformed markers"
    return 1
  fi
  shopt -s nullglob
  for f in "$blocks"/*; do
    kind="${f##*.}"
    IFS=$'\t' read -r line arg <"$f"
    case "$kind" in
      root | after) ;; # read before the first block, so the scratch directory could be made
      write)
        case "$arg" in /* | *..*)
          bad "$page:$line: write path '$arg' must be relative and stay inside the tree"
          continue
          ;;
        esac
        mkdir -p "$dir/$(dirname "$arg")"
        tail -n +2 "$f" >"$dir/$arg"
        files_written=$((files_written + 1))
        # An edit made while the server runs is seen on the next request by its mtime.
        [ -n "$srv_pid" ] && sleep 0.05
        ;;
      run)
        blocks_run=$((blocks_run + 1))
        run_commands "$page" "$line" "$f" "$dir" "$root" "$port"
        ;;
      serve)
        blocks_run=$((blocks_run + 1))
        servers_run=$((servers_run + 1))
        stop_server
        if start_server "$page" "$line" "$f" "$dir" "$root"; then port="$srv_port"; else port=0; fi
        ;;
      stop)
        stop_server
        port=0
        ;;
      *) bad "$page:$line: unknown marker liar:$kind" ;;
    esac
  done
  shopt -u nullglob
  stop_server
}

# run_commands <page> <line> <block> <dir> <root> <port>
run_commands() {
  local page="$1" line="$2" block="$3" dir="$4" root="$5" port="$6"
  local cmd="" expected="$scratch/expected" n=0 text
  : >"$expected"
  flush() {
    [ -n "$cmd" ] || return 0
    commands_run=$((commands_run + 1))
    local shown="$cmd"
    if [ "$port" != 0 ]; then
      cmd="${cmd//localhost:8080/127.0.0.1:$port}"
      cmd="${cmd//127.0.0.1:8080/127.0.0.1:$port}"
    fi
    (cd "$dir" && PATH="$bin:$PATH" timeout 60 bash -c "$cmd" 2>&1 || true) >"$scratch/actual.raw"
    norm "$dir" "$root" "$port" <"$scratch/actual.raw" >"$scratch/actual"
    norm "$dir" "$root" "$port" <"$expected" >"$scratch/expected.n"
    compare "$page:$line: output of '$shown' differs from the page" "$scratch/expected.n" "$scratch/actual" || true
    cmd=""
    : >"$expected"
  }
  while IFS= read -r text; do
    n=$((n + 1))
    [ "$n" -eq 1 ] && continue # the "<line>\t<arg>" header
    if [[ "$text" == '$ '* ]]; then
      flush
      cmd="${text:2}"
    else
      printf '%s\n' "$text" >>"$expected"
    fi
  done <"$block"
  flush
}

# start_server <page> <line> <block> <dir> <root>: sets srv_pid and srv_port. The block is
# "$ liar serve ..." and what it printed up to the line saying it is listening. It cannot run
# in a command substitution, which would lose the pid.
start_server() {
  local page="$1" line="$2" block="$3" dir="$4" root="$5"
  local cmdline args log="$scratch/serve.log" expected="$scratch/expected" p=""
  srv_port=0
  cmdline="$(sed -n '2p' "$block")"
  if [[ "$cmdline" != '$ liar serve'* ]]; then
    bad "$page:$line: a liar:serve block starts with '\$ liar serve', not '$cmdline'"
    return 1
  fi
  args="${cmdline#\$ liar serve}"
  : >"$log"
  # shellcheck disable=SC2086 # the flags are words on purpose
  (cd "$dir" && exec env PATH="$bin:$PATH" liar serve $args --port 0) >"$log" 2>&1 &
  srv_pid=$!
  if ! p="$(wait_port "$page:$line" "$srv_pid" "$log" 30 2>"$scratch/wait.err")"; then
    bad "$page:$line: liar serve never reported a port"
    sed 's/^/        /' "$scratch/wait.err" >&2
    return 1
  fi
  tail -n +3 "$block" >"$expected"
  norm "$dir" "$root" "$p" <"$log" >"$scratch/actual"
  norm "$dir" "$root" "$p" <"$expected" >"$scratch/expected.n"
  compare "$page:$line: start-up output of '${cmdline:2}' differs from the page" "$scratch/expected.n" "$scratch/actual" || true
  srv_port="$p"
}

step "runnable blocks: every marked block runs in a scratch tree and its output matches the page"
for page in "${pages[@]}"; do
  before=$fail
  run_page "$page"
  [ "$fail" = "$before" ] && ok "$page"
done
ok "$blocks_run blocks, $commands_run commands, $files_written files written, $servers_run servers started"

# ────────────────────────────────────────────────────────────────────────────
# Commands, flags and library members

step "every command, flag and built-in library member a page names exists in the binary"
if [ "${#pages[@]}" -eq 0 ]; then
  ok "no page to check"
elif LIAR="$LIAR" "$here/systest/commands-exist.sh" "${pages[@]}" 2>"$scratch/ce.err"; then
  ok "$(tail -n 1 "$scratch/ce.err")"
else
  bad "commands-exist.sh found references the binary does not have"
  sed 's/^/        /' "$scratch/ce.err" >&2
fi

# ────────────────────────────────────────────────────────────────────────────
# Prose

if [ "$whole_tree" = 1 ]; then
  step "prose: no em dash and no listed word"
  if "$here/systest/prose.sh" "$root" >"$scratch/prose.out" 2>&1; then
    ok "prose.sh passed"
  else
    bad "prose.sh found prose that the writing rules rule out"
    grep -F 'FAIL:' "$scratch/prose.out" | sed 's/^ *FAIL: /        /' >&2
  fi
fi

# ────────────────────────────────────────────────────────────────────────────
# Links and anchors

# slugs <file>: the anchors GitHub gives a markdown file's headings.
slugs() {
  awk "$FENCE_AWK"'
  fence($0) { next }
  infence { next }
  /^#+ / {
    t = $0
    sub(/^#+ +/, "", t); sub(/ +#+ *$/, "", t)
    gsub(/\]\([^)]*\)/, "", t); gsub(/[[`*]/, "", t)
    t = tolower(t)
    gsub(/[^a-z0-9 _-]/, "", t)
    gsub(/ /, "-", t)
    seen[t]++
    print (seen[t] > 1 ? t "-" (seen[t] - 1) : t)
  }' "$1"
}

# links <file>: "<line>\t<target>" for each markdown link outside code.
links() {
  awk "$FENCE_AWK"'
  fence($0) { next }
  infence { next }
  {
    rest = $0
    gsub(/`[^`]*`/, "", rest)
    while (match(rest, /\]\([^)]*\)/)) {
      t = substr(rest, RSTART + 2, RLENGTH - 3)
      sub(/ .*/, "", t)
      printf "%d\t%s\n", FNR, t
      rest = substr(rest, RSTART + RLENGTH)
    }
  }' "$1"
}

# url_allowed <page> <url>. A name under example.com is reserved for documentation (RFC 2606),
# so it stands for a real API in an example without sending a reader to one.
url_allowed() {
  local u="$2" a e extra_urls=()
  [[ "$1" != */* || "$1" == .github/* ]] && extra_urls=("${ROOT_URLS[@]}")
  for e in "${EXTRA_URLS[@]}"; do
    # shellcheck disable=SC2053 # the glob is a pattern on purpose
    [[ "$1" == ${e%%$'\t'*} ]] && extra_urls+=("${e#*$'\t'}")
  done
  [[ "$u" =~ ^https?://([a-z0-9-]+\.)*example\.com(:[0-9]+)?(/|$) ]] && return 0
  for a in "${ALLOWED_URLS[@]}" "${LOOPBACK_URLS[@]}" "${extra_urls[@]}"; do
    case "$u" in "$a" | "$a"/* | "$a":*) return 0 ;; esac
  done
  return 1
}

# target_problem <file> <anchor>: why <anchor> is not in <file>, or nothing. A line of a file
# that is not Markdown is #L<n> or #L<n>-L<m>, as GitHub numbers them; a Markdown file's anchor is
# the slug of one of its headings.
target_problem() {
  local file="$1" anchor="$2" lines last
  [ -n "$anchor" ] || return 0
  if [ -f "$file" ] && [[ "$file" != *.md && "$anchor" =~ ^L([0-9]+)(-L([0-9]+))?$ ]]; then
    lines="$(wc -l <"$file")"
    last="${BASH_REMATCH[3]:-${BASH_REMATCH[1]}}"
    [ "$last" -le "$lines" ] || echo "$file has $lines lines, not $last"
  elif [[ "$file" != *.md ]] || ! slugs "$file" | grep -qxF -- "$anchor"; then
    echo "$file has no heading #$anchor"
  fi
}

# mapped_problem <url>: for a URL of a file of this repository, or of a page of the docs when
# --docs names its source, why it does not resolve; nothing for a URL that resolves or names
# neither. It prints "-" for a URL that names neither, so the caller can tell the two apart.
mapped_problem() {
  local u="$1" path anchor="" file
  [[ "$u" == *'#'* ]] && anchor="${u#*#}"
  path="${u%%#*}"
  if [[ "$path" =~ ^$REPO_URL/(blob|tree)/main/(.+)$ ]]; then
    file="$here/${BASH_REMATCH[2]%/}"
  elif [ -n "$docs_src" ] && [[ "$path" == "$DOCS_URL" || "$path" == "$DOCS_URL/"* ]]; then
    path="${path#"$DOCS_URL"}"
    path="${path#/}"
    case "$path" in "" | */) path="${path}README.html" ;; esac
    [[ "$path" == *.html ]] || {
      echo "$u is not a page of the docs"
      return
    }
    # mdBook builds a folder's README.md as its index.html.
    file="$docs_src/${path%.html}.md"
    [[ "$path" == index.html || "$path" == */index.html ]] && file="$docs_src/${path%index.html}README.md"
  else
    echo -
    return
  fi
  if [ ! -e "$file" ]; then
    echo "${file#"$here"/} does not exist"
    return
  fi
  target_problem "$file" "$anchor"
}

step "every internal link and #anchor resolves, and every URL is on the allowlist (${ALLOWED_URLS[*]}, loopback)"
links_checked=0
links_bad=0
for page in "${link_pages[@]}"; do
  pdir="$(dirname "$page")"
  while IFS=$'\t' read -r line target; do
    [ -n "$target" ] || continue
    links_checked=$((links_checked + 1))
    case "$target" in
      http://* | https://*)
        problem="$(mapped_problem "$target")"
        if [ "$problem" != - ] && [ -n "$problem" ]; then
          bad "$page:$line: link to $target: $problem"
          links_bad=$((links_bad + 1))
        elif ! url_allowed "$page" "$target"; then
          bad "$page:$line: link to $target is not on the allowlist"
          links_bad=$((links_bad + 1))
        fi
        continue
        ;;
      *:*)
        bad "$page:$line: link '$target' has a scheme that is not allowed"
        links_bad=$((links_bad + 1))
        continue
        ;;
    esac
    path="${target%%#*}"
    anchor=""
    [[ "$target" == *'#'* ]] && anchor="${target#*#}"
    if [ -z "$path" ]; then file="$page"; else file="$pdir/$path"; fi
    if [ ! -e "$file" ]; then
      bad "$page:$line: link to $target: $file does not exist"
      links_bad=$((links_bad + 1))
      continue
    fi
    problem="$(target_problem "$file" "$anchor")"
    if [ -n "$problem" ]; then
      bad "$page:$line: link to $target: $problem"
      links_bad=$((links_bad + 1))
    fi
  done < <(links "$page")
  # A bare URL anywhere in the file, fenced or not, is held to the same list.
  while IFS=: read -r line url; do
    url="${url%%[.,;:]}"
    url_allowed "$page" "$url" || {
      bad "$page:$line: $url is not on the allowlist"
      links_bad=$((links_bad + 1))
    }
  done < <(grep -noE "https?://[^] )>\"\`'<]+" "$page" || true)
done
[ "$links_bad" = 0 ] && ok "$links_checked links checked across ${#link_pages[@]} pages"

finish
