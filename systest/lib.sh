# shellcheck shell=bash
# What the scripts in systest/ share. Each sources it from the repository root after setting
# `prog`, its own name in the messages it prints:
#
#   prog=tap
#   . systest/lib.sh
#
# It is not run on its own, and sourcing it checks the userland before anything else runs.
#
# systest needs GNU userland: bash 4 or later, GNU sed (`sed -i`), GNU realpath (`-m`), GNU date
# (`%N`) and a timeout that takes `--kill-after` and exits 124 when time runs out. The
# devcontainer and CI's Linux runners have them. They are checked once, here, and a machine
# without them is told so, not worked around: BSD and macOS tools differ in ways that would each
# need a script of their own to hold true.
#
# timeout is held to what the scripts use, not to its `--version` naming GNU: Ubuntu 26.04, which
# CI's ubuntu-latest runs, ships uutils' timeout, which does the same.

: "${prog:?lib.sh: set prog before sourcing it}"

# die <message>: says why on stderr and exits 1.
die() {
  echo "$prog: $*" >&2
  exit 1
}

gnu_userland() {
  local lacks=()
  [ "${BASH_VERSINFO[0]}" -ge 4 ] || lacks+=("bash 4 or later (this is bash $BASH_VERSION)")
  sed --version 2>/dev/null | grep -q 'GNU sed' || lacks+=("GNU sed")
  realpath -m / >/dev/null 2>&1 || lacks+=("GNU realpath (-m)")
  [[ "$(date +%N 2>/dev/null)" =~ ^[0-9]+$ ]] || lacks+=("GNU date (%N)")
  # A tenth of a second: every script sources this file, so a whole second here is paid many times.
  local code=0
  timeout --kill-after=0.1 0.1 sleep 5 >/dev/null 2>&1 || code=$?
  [ "$code" = 124 ] || lacks+=("a timeout that takes --kill-after and exits 124 (GNU's or uutils')")
  if [ "${#lacks[@]}" -gt 0 ]; then
    echo "$prog: the system tests need GNU userland, as the devcontainer and CI have; this machine lacks:" >&2
    printf '  %s\n' "${lacks[@]}" >&2
    exit 127
  fi
}
gnu_userland

# A LIAR_ variable exported in the caller's shell (LIAR_PORT, LIAR_CLOCK) is read by every liar a
# script runs and would change what it checks. Clear them all here; a script that wants one sets it
# on the command it runs. LIAR, the binary under test, does not start with LIAR_ and is kept.
while IFS= read -r _name; do
  unset "$_name"
done < <(compgen -e | grep '^LIAR_' || true)
unset _name

# need <tool>...: exits 127 naming the first of them that is not on PATH.
need() {
  local tool
  for tool in "$@"; do
    command -v "$tool" >/dev/null 2>&1 || {
      echo "$prog: $tool not found on PATH" >&2
      exit 127
    }
  done
}

# resolve_liar: sets LIAR to the absolute path of the binary under test, $LIAR as the caller gave it
# (a path, or a name on PATH) and `liar` when it gave none. Call it from the repository root, which a
# relative LIAR is relative to.
resolve_liar() {
  LIAR="${LIAR:-liar}"
  command -v "$LIAR" >/dev/null 2>&1 || {
    echo "$prog: '$LIAR' not found; run 'go install ./cmd/liar' or set LIAR" >&2
    exit 127
  }
  LIAR="$(realpath "$(command -v "$LIAR")")"
}

# The outcome of a script: step names a section, ok and bad report one check, and finish ends the
# script, exiting 1 if anything was bad.
fail=0
step() { printf '── %s\n' "$1"; }
ok() { echo "   ok: $1"; }
bad() {
  echo "   FAIL: $1" >&2
  fail=1
}
finish() {
  echo
  if [ "$fail" = 0 ]; then
    echo "$prog: all checks passed"
  else
    echo "$prog: FAILED" >&2
    exit 1
  fi
}

# unrunnable_scripts <root>: the *.sh files git tracks in <root> that something runs by name, as the
# first word of a command in the justfile, a script, a hook or a workflow, and whose mode in the
# index is not 100755. A checkout of one is a file the shell refuses, and git holds the mode the
# committer's filesystem had. A file that is only sourced (lib.sh) or handed to an interpreter
# (`sh scripts/given.sh`) needs no mode and is not listed. Needs git.
unrunnable_scripts() {
  local root="$1" mode path pattern
  local callers=()
  mapfile -t callers < <(git -C "$root" ls-files -- justfile '*.sh' '.githooks/*' '.github/workflows/*')
  while read -r mode path; do
    [ "$mode" = 100755 ] && continue
    pattern="(^|[;&|(:\`]|then|do|else)[[:space:]]*(\./)?${path//./\\.}([[:space:]]|\$|\"|\')"
    (cd "$root" && grep -qE -- "$pattern" "${callers[@]}") && echo "$path"
  done < <(git -C "$root" ls-files -s -- '*.sh' | awk '{print $1, $4}')
  return 0
}

# wait_port <what> <pid> <log> [seconds]: prints the port a `liar serve` or `liar mcp` started
# as <pid> says it listens on in <log>, waiting up to <seconds> (default 5). The line appears
# only once the socket is bound. Returns 1, saying why on stderr and showing the log, if the
# process ends first or never says.
wait_port() {
  local what="$1" pid="$2" log="$3" tries=$((${4:-5} * 20)) port="" _
  for _ in $(seq 1 "$tries"); do
    port="$(sed -n 's/.*listening on \(https\{0,1\}:\/\/\)\{0,1\}[^ ]*:\([0-9][0-9]*\)$/\2/p' "$log" | head -n 1)"
    [ -n "$port" ] && break
    kill -0 "$pid" 2>/dev/null || {
      echo "$prog: $what: server exited before binding" >&2
      cat "$log" >&2
      return 1
    }
    sleep 0.05
  done
  [ -n "$port" ] || {
    echo "$prog: $what: server never reported a port" >&2
    cat "$log" >&2
    return 1
  }
  echo "$port"
}

# hrefs <file>: "<line>\t<href-or-src value>" for every href="..." or src="...".
hrefs() {
  awk '
  {
    line = $0
    while (match(line, /(href|src)="[^"]*"/)) {
      full = substr(line, RSTART, RLENGTH)
      val = full
      sub(/^(href|src)="/, "", val)
      sub(/"$/, "", val)
      printf "%d\t%s\n", FNR, val
      line = substr(line, RSTART + RLENGTH)
    }
  }' "$1"
}

# ids <html file>: every id="..." value the page defines (mdBook's own heading anchors
# among them: its slugifier is not assumed to agree with GitHub's). docs-built.sh and pages.sh
# read built HTML with these two.
ids() { grep -oE 'id="[^"]*"' "$1" | sed -E 's/^id="//; s/"$//' | sort -u; }

# FENCE_AWK defines fence(line) for an awk program that must tell a fenced block from prose,
# as CommonMark does: a fence is three or more backticks or tildes, indented by at most three
# spaces; it is closed by a fence of the same character at least as long and with nothing after
# it; and the info string of a backtick fence holds no backtick. A shorter fence, or the other
# character, inside a block is the block's own text.
#
# fence returns 1 on the line that opens a block, 2 on the one that closes it and 0 on every
# other, and the variable infence is true on the lines between. A program reading several files
# sets infence = 0 at the first line of each. Use it as awk "$FENCE_AWK $program".
# mawk has no {n,m} intervals, so none is used.
# shellcheck disable=SC2034,SC2016 # read by the scripts that source this; $ here is awk's, not the shell's
FENCE_AWK='
function fence(line,    sp, rest, ch, n) {
  match(line, /^ */)
  sp = RLENGTH
  if (sp > 3) return 0
  rest = substr(line, sp + 1)
  ch = substr(rest, 1, 1)
  if (ch != "`" && ch != "~") return 0
  match(rest, ch == "`" ? "^`+" : "^~+")
  n = RLENGTH
  if (n < 3) return 0
  rest = substr(rest, n + 1)
  if (!infence) {
    if (ch == "`" && index(rest, "`")) return 0
    infence = 1; fchar = ch; flen = n
    return 1
  }
  if (ch == fchar && n >= flen && rest ~ /^[ \t]*$/) { infence = 0; return 2 }
  return 0
}
'
