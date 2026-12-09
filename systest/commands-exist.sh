#!/usr/bin/env bash
# Checks that what markdown files say about liar exists in the built binary.
# Not tied to the documentation site: an agent skill's files can be held to the same
# check, which is why it is a script of its own and not a function of docs.sh.
#
# In a fenced block, a line starting "$ " is a command line; in prose, an inline code
# span is checked when it names liar. Four things are held to the binary:
#
#   liar <command>    <command> is one cmd/liar/testdata/cli.json lists
#   --flag, -f        the flag is one cli.json lists for that command, spelt exactly as
#                     it is: --port, not -port; -v, not --v. A bare `--flag` span is
#                     held to the union over every command
#   LIAR_<NAME>       anywhere on a line, prose or block: a variable cli.json lists, or a
#                     LIAR_VAR_ or LIAR_VAR_FILE_ binding of any name. A name a block's
#                     command line sets and its output shows liar warning about is shown
#                     on purpose, and is not held
#   api.<name>        <name> is a member of liar/api.libsonnet as the binary embeds it,
#   errors.<name>     and likewise for every library it embeds: errors, store, time,
#   jwt.<name>, ...   uuid, crypto, jwt and url
#
# cli.json is written by a Go test from the command tree itself (go test ./cmd/liar
# -update), so it is what the binary built from this tree has.
#
# Only a segment that starts with `liar` is read, so `curl -s` and `jq -r` are not.
#
#   ./systest/commands-exist.sh skill/*.md
#   LIAR=./liar CLI_JSON=path/to/cli.json ./systest/commands-exist.sh skill/*.md
set -euo pipefail

prog=commands-exist
# shellcheck source=systest/lib.sh
. "$(dirname "$0")/lib.sh"

CLI_JSON="${CLI_JSON:-$(dirname "$0")/../cmd/liar/testdata/cli.json}"
need jq
resolve_liar
[ -r "$CLI_JSON" ] || {
  echo "commands-exist: $CLI_JSON not found; run 'go test ./cmd/liar -update' or set CLI_JSON" >&2
  exit 127
}
[ "$#" -gt 0 ] || {
  echo "usage: commands-exist.sh file.md ..." >&2
  exit 2
}

scratch="$(mktemp -d)"
trap 'rm -rf "$scratch"' EXIT

# What the binary has: one "cmd <command>" line per command, one "flag <spelling> <command>" line
# per spelling of each of its flags (--long, and -s for a shorthand), one "env <variable>" line
# per variable, and one "member <library> <member>" line per library member, hidden ones
# included.
tables="$scratch/tables"
jq -r '.commands[]
  | (.name | split(" ")) as $words
  | select(($words | length) == 2)
  | $words[1] as $c
  | "cmd \($c)",
    (.flags[] | "flag --\(.name) \($c)", (select(.shorthand) | "flag -\(.shorthand) \($c)"))' \
  "$CLI_JSON" >"$tables"
grep -q '^cmd serve$' "$tables" || die "$CLI_JSON lists no serve command"
jq -r '[.commands[] | (.file_env // empty), (.flags[] | .env // empty)] | unique[] | "env \(.)"' \
  "$CLI_JSON" >>"$tables"
grep -q '^env LIAR_PORT$' "$tables" || die "$CLI_JSON lists no LIAR_PORT variable"
cat >"$scratch/members.jsonnet" <<'EOF'
{
  api: std.objectFieldsAll(import 'liar/api.libsonnet'),
  errors: std.objectFieldsAll(import 'liar/errors.libsonnet'),
  store: std.objectFieldsAll(import 'liar/store.libsonnet'),
  time: std.objectFieldsAll(import 'liar/time.libsonnet'),
  uuid: std.objectFieldsAll(import 'liar/uuid.libsonnet'),
  crypto: std.objectFieldsAll(import 'liar/crypto.libsonnet'),
  jwt: std.objectFieldsAll(import 'liar/jwt.libsonnet'),
  url: std.objectFieldsAll(import 'liar/url.libsonnet'),
  jsonpatch: std.objectFieldsAll(import 'liar/jsonpatch.libsonnet'),
}
EOF
members="$("$LIAR" eval "$scratch/members.jsonnet" 2>&1)" || {
  echo "commands-exist: liar eval could not list the library members: $members" >&2
  exit 1
}
jq -r 'to_entries[] | .key as $lib | .value[] | "member \($lib) \(.)"' <<<"$members" >>"$tables"
grep -q '^member api ' "$tables" || die "the binary listed no api.libsonnet members"

awk -v tables="$tables" "$FENCE_AWK"'
BEGIN {
  while ((getline line < tables) > 0) {
    n = split(line, f, " ")
    if (f[1] == "cmd") cmd[f[2]] = 1
    else if (f[1] == "flag") { flag[f[3] SUBSEP f[2]] = 1; anyflag[f[2]] = 1 }
    else if (f[1] == "member") member[f[2] SUBSEP f[3]] = 1
    else if (f[1] == "env") {
      env[f[2]] = 1
      if (f[2] ~ /<[a-z]+>$/) { p = f[2]; sub(/<[a-z]+>$/, "", p); envprefix[p] = 1 }
    }
  }
  bad = 0; checked = 0
}
function fail(msg) { printf "%s:%d: %s\n", FILENAME, FNR, msg; bad++ }

function knownenv(name,    p) {
  if (name in env || name == "LIAR_" || name in envprefix) return 1
  if (name ~ /</) return 0
  for (p in envprefix) if (index(name, p) == 1 && length(name) > length(p)) return 1
  return 0
}

# Every LIAR_ name on a line. One a command line names and liar does not read is held until
# the output after it shows liar warning about it.
function envnames(s, cmdline,    name) {
  gsub(/warning: LIAR_[A-Za-z0-9_]+ is not a variable/, "", s)
  while (match(s, /(^|[^A-Za-z0-9_])LIAR_[A-Za-z0-9_]*(<[a-z]+>)?/)) {
    name = substr(s, RSTART, RLENGTH)
    s = substr(s, RSTART + RLENGTH)
    if (substr(name, 1, 1) != "L") name = substr(name, 2)
    checked++
    if (knownenv(name)) continue
    if (cmdline) pending[name] = FNR
    else fail("liar reads no variable " name)
  }
}
function warned(line,    name) {
  for (name in pending) if (index(line, "warning: " name " is not a variable")) delete pending[name]
}
function flush(    name) {
  for (name in pending) { printf "%s:%d: %s\n", FILENAME, pending[name], "liar reads no variable " name; bad++ }
  split("", pending)
}

# One command line. Each segment that starts with `liar` names a command and its flags.
function commandline(s,    n, segs, i, seg, tok, t, j, name, sub_) {
  gsub(/\|\||&&|;|\|/, "\001", s)
  n = split(s, segs, "\001")
  for (i = 1; i <= n; i++) {
    seg = segs[i]
    sub(/^ +/, "", seg)
    while (seg ~ /^[A-Za-z_][A-Za-z0-9_]*=[^ ]* +/) sub(/^[A-Za-z_][A-Za-z0-9_]*=[^ ]* +/, "", seg)
    if (seg !~ /^liar( |$)/) continue
    t = split(seg, tok, " ")
    if (t < 2 || tok[2] ~ /^-/) continue
    sub_ = tok[2]
    if (sub_ ~ /^</) continue # a placeholder such as <command>, not a name
    checked++
    if (!(sub_ in cmd)) { fail("unknown command: liar " sub_); continue }
    for (j = 3; j <= t; j++) {
      if (tok[j] !~ /^--?[A-Za-z]/) continue
      name = tok[j]; sub(/=.*/, "", name)
      checked++
      if (!((sub_ SUBSEP name) in flag)) fail("liar " sub_ " has no flag " name)
    }
  }
}

function span(sp,    name, lib, m) {
  if (sp ~ /^([A-Za-z_][A-Za-z0-9_]*=[^ ]* +)*liar( |$)/) return commandline(sp)
  # A command with flags and no leading "liar": any command the binary lists, not a
  # fixed few, so a new one is held to its flags from the day it exists.
  if (sp ~ /^[a-z][a-z-]* +-/) {
    if (!(substr(sp, 1, index(sp, " ") - 1) in cmd)) return
    return commandline("liar " sp)
  }
  if (sp ~ /^--?[A-Za-z][A-Za-z0-9-]*(=.*| .*)?$/) {
    name = sp; sub(/[= ].*/, "", name)
    checked++
    if (!(name in anyflag)) fail("no command has a flag " name)
    return
  }
  if (sp ~ /^(api|errors|store|time|uuid|crypto|jwt|url)\.[A-Za-z_][A-Za-z0-9_]*/) {
    lib = sp; sub(/\..*/, "", lib)
    m = sp; sub(/^[a-z]+\./, "", m); sub(/[^A-Za-z0-9_].*/, "", m)
    checked++
    if (!((lib SUBSEP m) in member)) fail(lib ".libsonnet has no member " m)
  }
}

FNR == 1 { flush(); infence = 0 }
fence($0) { flush(); next }
infence {
  if ($0 ~ /^\$ /) { flush(); envnames($0, 1); commandline(substr($0, 3)) }
  else { warned($0); envnames($0, 0) }
  next
}
{
  envnames($0, 0)
  rest = $0
  while (match(rest, /`[^`]+`/)) {
    span(substr(rest, RSTART + 1, RLENGTH - 2))
    rest = substr(rest, RSTART + RLENGTH)
  }
}
END {
  flush()
  printf "commands-exist: %d references checked, %d wrong\n", checked, bad > "/dev/stderr"
  exit bad ? 1 : 0
}
' "$@"
