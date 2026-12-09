#!/usr/bin/env bash
# Holds the other scripts in this directory to the faults they once had, each through
# a fixture of its own: commands-exist.sh checks a command it used to skip, a flag
# spelt with the wrong dashes and a LIAR_ variable liar does not read, run.sh
# notices a suite nobody listed and cleans up after a server that never came up, and
# lib.sh's fence tracker reads ~~~ fences and fences longer than three backticks, which the
# four copies of it before did not. run.sh without Hurl says where to get it,
# public-text.sh finds a decision ID or a name of what is not public in any file and a Go version a page asks for
# that go.mod does not require, docs.sh runs a page on the files of the page it carries on from and holds a link
# to this repository on GitHub to a file it has, prose.sh finds an
# em dash or a listed word in prose and not in code, and lib.sh's unrunnable_scripts names a script run by
# name that git holds as 644, which is how `just corpus` once could not start. docs-built.sh fails on
# a link that leaves the docs, pins the links to liar's code to a ref, and follows a redirect page
# to the page that holds an anchor, and llms-txt.sh finds a chapter llms.txt leaves out. lib.sh's
# preflight accepts a timeout that works whatever its --version calls it, which it once refused
# when it was not GNU's.
#
#   ./systest/selftest.sh
#   LIAR=./liar ./systest/selftest.sh
set -euo pipefail

cd "$(dirname "$0")/.."
prog=selftest
# shellcheck source=systest/lib.sh
. systest/lib.sh

need jq git
resolve_liar

scratch="$(mktemp -d)"
trap 'rm -rf "$scratch"' EXIT

# ── commands-exist.sh ────────────────────────────────────────────────────────────────
step "commands-exist.sh checks import and routes spans, and holds flags to their exact spelling"
cat >"$scratch/good.md" <<'MD'
Run `import --stateless` or `routes --json`, and use `api.list` or `jwt.verify` from a router.
`liar serve -v --port 0 --no-reload` and a bare `--var` or `-q` are fine.
MD
cat >"$scratch/bad.md" <<'MD'
Run `import --nosuchflag` or `routes --alsowrong`, and use `api.nosuchmember` or `time.today()`.
A stale `liar serve -port 0`, a bare `-V`, and `eval --v` spelt with the wrong dashes.
MD
if LIAR="$LIAR" ./systest/commands-exist.sh "$scratch/good.md" >"$scratch/good.err" 2>&1; then
  ok "real flags on import, routes and serve are accepted"
else
  bad "a real flag was refused: $(cat "$scratch/good.err")"
fi
if LIAR="$LIAR" ./systest/commands-exist.sh "$scratch/bad.md" >"$scratch/bad.err" 2>&1; then
  bad "wrong flags were accepted"
else
  for want in "liar import has no flag --nosuchflag" "liar routes has no flag --alsowrong" \
    "api.libsonnet has no member nosuchmember" "time.libsonnet has no member today" "liar serve has no flag -port" \
    "no command has a flag -V" "liar eval has no flag --v"; do
    if grep -qF -- "$want" "$scratch/bad.err"; then
      ok "reports: $want"
    else
      bad "did not report: $want ($(cat "$scratch/bad.err"))"
    fi
  done
fi

step "commands-exist.sh holds every LIAR_ name to the variables liar reads"
cat >"$scratch/env-good.md" <<'MD'
Set `LIAR_PORT=8081`, `LIAR_VAR_scenario=empty` or `LIAR_VAR_FILE_<name>`; a bare `LIAR_` prefix.
```sh
$ LIAR_TIMOUT=5s liar version
liar: warning: LIAR_TIMOUT is not a variable liar reads; nearest: LIAR_TIMEOUT
```
MD
cat >"$scratch/env-bad.md" <<'MD'
In prose, `LIAR_ADRR`; in a block, a command line no warning follows:
```sh
$ LIAR_NOPE=1 liar version
```
MD
if LIAR="$LIAR" ./systest/commands-exist.sh "$scratch/env-good.md" >"$scratch/env-good.err" 2>&1; then
  ok "real variables, bindings and a typo the output warns about are accepted"
else
  bad "a real variable was refused: $(cat "$scratch/env-good.err")"
fi
if LIAR="$LIAR" ./systest/commands-exist.sh "$scratch/env-bad.md" >"$scratch/env-bad.err" 2>&1; then
  bad "unknown variables were accepted"
else
  for want in "liar reads no variable LIAR_ADRR" "liar reads no variable LIAR_NOPE"; do
    if grep -qF -- "$want" "$scratch/env-bad.err"; then
      ok "reports: $want"
    else
      bad "did not report: $want ($(cat "$scratch/env-bad.err"))"
    fi
  done
fi

# ── run.sh ───────────────────────────────────────────────────────────────────────────
# A copy of run.sh in a tree of its own, so an extra suite file and a server that
# never binds can be arranged without touching the real one.
tree="$scratch/tree"
mkdir -p "$tree/systest" "$tree/bin" "$tree/tmp"
cp systest/run.sh systest/lib.sh "$tree/systest/"
cat >"$tree/bin/hurl" <<'SH'
#!/bin/sh
exit 0
SH
cat >"$tree/bin/liar" <<'SH'
#!/bin/sh
exit 1
SH
chmod +x "$tree/bin/hurl" "$tree/bin/liar"

step "run.sh fails on a systest/*.hurl file that has no row in its suite table"
touch "$tree/systest/orphan.hurl"
if (cd "$tree" && PATH="$tree/bin:$PATH" TMPDIR="$tree/tmp" LIAR="$tree/bin/liar" ./systest/run.sh >"$scratch/orphan.out" 2>&1); then
  bad "run.sh passed with an orphan systest/orphan.hurl"
elif grep -q 'orphan.hurl' "$scratch/orphan.out"; then
  ok "run.sh names systest/orphan.hurl"
else
  bad "run.sh failed without naming the orphan: $(cat "$scratch/orphan.out")"
fi
rm "$tree/systest/orphan.hurl"

step "run.sh without Hurl names where to get it"
# Everything on PATH but hurl, so the rest of the preflight still finds its tools.
nohurl="$scratch/nohurl"
mkdir -p "$nohurl"
IFS=: read -ra path_dirs <<<"$PATH"
for d in "${path_dirs[@]}"; do
  for f in "$d"/*; do
    [ -e "$f" ] || continue
    n="$(basename "$f")"
    [ "$n" = hurl ] || [ -e "$nohurl/$n" ] || ln -s "$f" "$nohurl/$n"
  done
done
if (cd "$tree" && PATH="$nohurl" LIAR="$tree/bin/liar" ./systest/run.sh >"$scratch/nohurl.out" 2>&1); then
  bad "run.sh passed without hurl on PATH"
elif grep -q 'scripts/install-tool.sh hurl' "$scratch/nohurl.out"; then
  ok "run.sh points at scripts/install-tool.sh hurl"
else
  bad "run.sh failed without naming install-tool.sh: $(cat "$scratch/nohurl.out")"
fi

step "run.sh leaves no temporary file behind when a server never binds"
(cd "$tree" && PATH="$tree/bin:$PATH" TMPDIR="$tree/tmp" LIAR="$tree/bin/liar" ./systest/run.sh minimal >"$scratch/leak.out" 2>&1) || true
left="$(find "$tree/tmp" -mindepth 1 | tr '\n' ' ')"
if [ -z "$left" ]; then
  ok "nothing left in TMPDIR"
else
  bad "left behind: $left"
fi

# ── lib.sh ───────────────────────────────────────────────────────────────────────────
step "lib.sh's fence tracker reads ~~~ fences and fences longer than three backticks"
mkdir "$scratch/fence"
# Each fenced block holds a command line naming a command liar has not got. It is only
# checked if the block is seen as a fence, since a "$ " line outside one is prose.
cat >"$scratch/fence/tilde.md" <<'MD'
~~~
$ liar nosuchtilde
~~~
MD
cat >"$scratch/fence/long.md" <<'MD'
````
```
$ liar nosuchlong
```
````
MD
cat >"$scratch/fence/mixed.md" <<'MD'
~~~~
~~~
$ liar nosuchmixed
~~~
~~~~
MD
cat >"$scratch/fence/after.md" <<'MD'
````
a fence that closes
````
Prose after it is read again: `liar serve -addr :0`.
MD
for want in "tilde:liar nosuchtilde" "long:liar nosuchlong" "mixed:liar nosuchmixed" "after:liar serve has no flag -addr"; do
  page="${want%%:*}"
  if LIAR="$LIAR" ./systest/commands-exist.sh "$scratch/fence/$page.md" >"$scratch/fence.err" 2>&1; then
    bad "$page.md: a fenced command line the binary does not have was accepted"
  elif grep -qF -- "${want#*:}" "$scratch/fence.err"; then
    ok "$page.md: reports ${want#*:}"
  else
    bad "$page.md: did not report ${want#*:} ($(cat "$scratch/fence.err"))"
  fi
done

step "docs.sh does not read links or headings, or run markers, inside any kind of fence"
mkdir "$scratch/docsfence"
cat >"$scratch/docsfence/ok.md" <<'MD'
# Fences

~~~md
# Not a heading
[not a link](missing.md)
~~~

````md
```
[nor this](missing.md)
```
````

<!-- liar:run -->
~~~
$ echo hello
hello
~~~
MD
if LIAR="$LIAR" ./systest/docs.sh "$scratch/docsfence/ok.md" >"$scratch/docsfence.out" 2>&1; then
  ok "a page whose only bad link and heading are fenced passes, and a ~~~ marked block runs"
else
  bad "docs.sh failed on a page with only fenced links: $(tail -n 8 "$scratch/docsfence.out")"
fi
cat >"$scratch/docsfence/anchor.md" <<'MD'
# Fences

[a heading that is only in a fence](#not-a-heading)

~~~md
# Not a heading
~~~
MD
if LIAR="$LIAR" ./systest/docs.sh "$scratch/docsfence/anchor.md" >"$scratch/docsfence.out" 2>&1; then
  bad "docs.sh accepted an anchor whose heading is inside a ~~~ fence"
elif grep -qF "has no heading #not-a-heading" "$scratch/docsfence.out"; then
  ok "an anchor to a heading inside a ~~~ fence is not found"
else
  bad "docs.sh failed without naming the anchor: $(tail -n 8 "$scratch/docsfence.out")"
fi

step "docs.sh runs the page a liar:after names first, in the same tree, and only under the same root"
mkdir "$scratch/docsafter"
cat >"$scratch/docsafter/first.md" <<'MD'
# First

<!-- liar:root /home/you/shared -->

<!-- liar:write made-by-first.txt -->
```
from the first page
```
MD
cat >"$scratch/docsafter/second.md" <<'MD'
# Second

<!-- liar:after first.md -->

<!-- liar:run -->
```sh
$ cat made-by-first.txt
from the first page
```
MD
if LIAR="$LIAR" ./systest/docs.sh "$scratch/docsafter/second.md" >"$scratch/docsafter.out" 2>&1; then
  ok "a page reads a file the page it continues wrote"
else
  bad "docs.sh did not run the page a liar:after names first: $(tail -n 8 "$scratch/docsafter.out")"
fi
cat >"$scratch/docsafter/elsewhere.md" <<'MD'
# Elsewhere

<!-- liar:root /home/you/other -->
<!-- liar:after first.md -->
MD
if LIAR="$LIAR" ./systest/docs.sh "$scratch/docsafter/elsewhere.md" >"$scratch/docsafter.out" 2>&1; then
  bad "docs.sh accepted a page whose root is not the root of the page it continues"
elif grep -qF "is not first.md's root" "$scratch/docsafter.out"; then
  ok "a page under another root than the page it continues fails, naming it"
else
  bad "docs.sh failed without naming the root: $(tail -n 8 "$scratch/docsafter.out")"
fi

step "docs.sh holds a link to this repository on GitHub to a file, line and heading it has, and one to the docs to a page of the source --docs names"
mkdir -p "$scratch/docsurl/src/guides"
printf '# Intro\n\n## Start here\n' >"$scratch/docsurl/src/README.md"
printf '# One\n' >"$scratch/docsurl/src/guides/one.md"
lines="$(wc -l <go.mod)"
cat >"$scratch/docsurl/good.md" <<MD
# Good

[go.mod](https://github.com/ph-s/liar/blob/main/go.mod#L1), [lines](https://github.com/ph-s/liar/blob/main/go.mod#L1-L$lines),
[examples](https://github.com/ph-s/liar/tree/main/examples), [the issues](https://github.com/ph-s/liar/issues),
[the docs](https://liar.ph-s.ch/docs/#start-here), [a guide](https://liar.ph-s.ch/docs/guides/one.html).
MD
if LIAR="$LIAR" ./systest/docs.sh --links --docs "$scratch/docsurl/src" "$scratch/docsurl/good.md" >"$scratch/docsurl.out" 2>&1; then
  ok "links to files, lines, a folder, the issues and pages of the docs that exist pass"
else
  bad "docs.sh failed on links that resolve: $(grep FAIL "$scratch/docsurl.out")"
fi
cat >"$scratch/docsurl/bad.md" <<MD
# Bad

[gone](https://github.com/ph-s/liar/blob/main/no/such.go), [past the end](https://github.com/ph-s/liar/blob/main/go.mod#L$((lines + 1))),
[no page](https://liar.ph-s.ch/docs/guides/two.html), [no heading](https://liar.ph-s.ch/docs/guides/one.html#nowhere).
MD
if LIAR="$LIAR" ./systest/docs.sh --links --docs "$scratch/docsurl/src" "$scratch/docsurl/bad.md" >"$scratch/docsurl.out" 2>&1; then
  bad "docs.sh accepted links that resolve to nothing"
else
  for want in "no/such.go does not exist" "go.mod has $lines lines, not $((lines + 1))" "guides/two.md does not exist" "has no heading #nowhere"; do
    if grep -qF -- "$want" "$scratch/docsurl.out"; then
      ok "reports: $want"
    else
      bad "did not report: $want ($(grep FAIL "$scratch/docsurl.out"))"
    fi
  done
fi

# ── prose.sh ─────────────────────────────────────────────────────────────────────────
# The em dash is built from its bytes, so this file holds none and prose.sh passes over it.
D="$(printf '\342\200\224')"
step "prose.sh finds an em dash or a listed word in prose, and not in code or in a file it is not given"
mkdir -p "$scratch/prose/skill" "$scratch/prose/notes"
cat >"$scratch/prose/skill/ok.md" <<MD
# Clean

A colon: where a dash would be. Inline code may hold one: \`a $D b\`.

\`\`\`
\$ liar version --help
liar version $D print the build version.
\`\`\`
MD
printf '# A record\n\nWritten as it was %s and kept so.\n' "$D" >"$scratch/prose/notes/old.md"
if ./systest/prose.sh "$scratch/prose" >"$scratch/prose.out" 2>&1; then
  ok "a dash in code, in a fence and in a page outside the prose passes"
else
  bad "prose.sh failed on clean prose: $(cat "$scratch/prose.out")"
fi
printf '# Dash\n\nOne line.\nA mock %s the file.\n' "$D" >"$scratch/prose/skill/dash.md"
if ./systest/prose.sh "$scratch/prose" >"$scratch/prose.out" 2>&1; then
  bad "prose.sh accepted an em dash in prose"
elif grep -qF 'skill/dash.md:4' "$scratch/prose.out"; then
  ok "an em dash in prose fails, naming its line"
else
  bad "prose.sh failed without naming the line: $(cat "$scratch/prose.out")"
fi
if ./systest/prose.sh "$scratch/prose" notes >"$scratch/prose.out" 2>&1; then
  bad "prose.sh accepted an em dash in a page it was given"
elif grep -qF 'notes/old.md:3' "$scratch/prose.out" && ! grep -qF 'skill/' "$scratch/prose.out"; then
  ok "the paths given replace the default, and a dash there fails"
else
  bad "prose.sh did not read only the paths given: $(cat "$scratch/prose.out")"
fi
rm "$scratch/prose/skill/dash.md" "$scratch/prose/notes/old.md"
printf '# Word\n\nThis lets you Leverage the router.\n' >"$scratch/prose/skill/word.md"
if ./systest/prose.sh "$scratch/prose" >"$scratch/prose.out" 2>&1; then
  bad "prose.sh accepted a listed word"
elif grep -qF 'skill/word.md:3' "$scratch/prose.out" && grep -qiF 'leverage' "$scratch/prose.out"; then
  ok "a listed word fails, in any case, naming it and its line"
else
  bad "prose.sh failed without naming the word: $(cat "$scratch/prose.out")"
fi
rm "$scratch/prose/skill/word.md"

step "prose.sh finds an em dash in the CLI's help and in code, and lets a code comment name a listed word"
mkdir -p "$scratch/prose/cmd/liar/testdata/help" "$scratch/prose/internal/x" "$scratch/prose/scripts"
printf 'package x\n\n// A comment that names the word leverage is code, not prose.\nvar s = "plain"\n' \
  >"$scratch/prose/internal/x/ok.go"
if ./systest/prose.sh "$scratch/prose" >"$scratch/prose.out" 2>&1; then
  ok "a listed word in a code comment passes"
else
  bad "prose.sh failed on a listed word in a code comment: $(cat "$scratch/prose.out")"
fi
rm "$scratch/prose/internal/x/ok.go"
# kind|path|line that is planted at line 3 of the file
while IFS='|' read -r kind path body; do
  mkdir -p "$(dirname "$scratch/prose/$path")"
  printf 'line one\nline two\n%s\n' "${body//@/$D}" >"$scratch/prose/$path"
  if ./systest/prose.sh "$scratch/prose" >"$scratch/prose.out" 2>&1; then
    bad "prose.sh accepted an em dash in $kind"
  elif grep -qF "$path:3" "$scratch/prose.out"; then
    ok "an em dash in $kind fails, naming its line"
  else
    bad "prose.sh failed without naming the line in $kind: $(cat "$scratch/prose.out")"
  fi
  rm "$scratch/prose/$path"
done <<'CASES'
a help golden|cmd/liar/testdata/help/x.txt|liar x @ print the thing.
a Go comment|internal/x/comment.go|// A comment @ with a dash.
a Go string|internal/x/string.go|var s = "a message @ with a dash"
a shell comment|scripts/comment.sh|# A comment @ with a dash.
a Jsonnet comment|internal/x/comment.jsonnet|// A comment @ with a dash.
CASES

# ── public-text.sh ───────────────────────────────────────────────────────────────────
step "public-text.sh finds a decision ID or a name of what is not public in any file, and only there"
tree="$scratch/tree"
mkdir -p "$tree/skill" "$tree/plugin" "$tree/cmd/liar/testdata/help" "$tree/internal/x" "$tree/systest"
echo 'Use liar, as D042 decided.' >"$tree/README.md"
echo 'Usage: liar serve (D104)' >"$tree/cmd/liar/testdata/help/serve.txt"
printf 'package x\n\n// A comment that cites D104.\nvar msg = "plain"\n' >"$tree/internal/x/x.go"
echo 'var _ = "D170 in a test"' >"$tree/internal/x/x_test.go"
P=LAUNCH
echo "The plan is in [the plan](../docs/$P.md)." >"$tree/skill/intro.md"
echo 'Read [the guide](../learn/guide.md).' >"$tree/plugin/a.md"
echo 'The rules are in AGENTS.md.' >"$tree/plugin/b.md"
echo 'The container runs .devcontainer/post-create.sh.' >"$tree/plugin/c.md"
echo 'Read <https://liar.ph-s.ch/docs/guide.html> or <https://docs.github.com/x>.' >"$tree/skill/urls.md"
echo 'Read [the docs](../docs/README.md) and [its theme](../docs/theme/liar.css).' >"$tree/plugin/docs.md"
echo "echo 'Use liar, as D997 decided, see docs/x.'" >"$tree/systest/selftest.sh"
if ./systest/public-text.sh "$tree" >"$scratch/pt.out" 2>&1; then
  bad "public-text.sh accepted a tree that cites a decision ID and names what is not public"
else
  for want in "README.md:1:" "cmd/liar/testdata/help/serve.txt:1:" "internal/x/x.go:3:" "internal/x/x_test.go:1:" "skill/intro.md:1:" "plugin/a.md:1:" "plugin/b.md:1:" "plugin/c.md:1:"; do
    if grep -qF -- "FAIL: $want" "$scratch/pt.out"; then
      ok "reports: $want"
    else
      bad "did not report: $want ($(cat "$scratch/pt.out"))"
    fi
  done
  for exempt in skill/urls.md plugin/docs.md systest/selftest.sh; do
    if grep -qF -- "FAIL: $exempt" "$scratch/pt.out"; then
      bad "reported what is exempt: $exempt"
    else
      ok "leaves alone: $exempt"
    fi
  done
fi
rm "$tree/README.md" "$tree/cmd/liar/testdata/help/serve.txt" "$tree/internal/x/x.go" "$tree/internal/x/x_test.go" \
  "$tree/skill/intro.md" "$tree/plugin/a.md" "$tree/plugin/b.md" "$tree/plugin/c.md"
if ./systest/public-text.sh "$tree" >"$scratch/pt.out" 2>&1; then
  ok "a tree with only public URLs and its own self-test passes"
else
  bad "a tree with only public URLs and its own self-test failed: $(cat "$scratch/pt.out")"
fi

step "public-text.sh finds a page that asks for a Go version go.mod does not require"
printf '%s\n' 'module example.com/x' '' 'go 1.30.2' >"$tree/go.mod"
echo 'You need Go 1.30.1 or later.' >"$tree/README.md"
echo 'Built with Go 1.30.2+ and nothing else.' >"$tree/skill/intro.md"
echo 'The study ran on Go 1.20.0.' >"$tree/skill/study.md"
if ./systest/public-text.sh "$tree" >"$scratch/pt.out" 2>&1; then
  bad "public-text.sh accepted a page that asks for Go 1.30.1 beside a go.mod that requires 1.30.2"
elif grep -qF -- "FAIL: README.md:1: asks for Go 1.30.1, and go.mod requires 1.30.2" "$scratch/pt.out"; then
  ok "reports: README.md:1: Go 1.30.1"
else
  bad "did not report README.md:1 ($(cat "$scratch/pt.out"))"
fi
for exempt in skill/intro.md skill/study.md; do
  if grep -qF -- "FAIL: $exempt" "$scratch/pt.out"; then
    bad "reported a page that asks for go.mod's version, or a record of the Go a study ran on: $exempt"
  else
    ok "leaves alone: $exempt"
  fi
done
echo 'You need Go 1.30.2 or later.' >"$tree/README.md"
if ./systest/public-text.sh "$tree" >"$scratch/pt.out" 2>&1; then
  ok "pages that ask for go.mod's version pass"
else
  bad "pages that ask for go.mod's version failed: $(cat "$scratch/pt.out")"
fi

# ── the preflight ────────────────────────────────────────────────────────────────────
step "a userland that is not GNU is refused, naming what it lacks"
mkdir "$scratch/bsd"
cat >"$scratch/bsd/sed" <<'SH'
#!/bin/sh
echo "usage: sed script [file ...]" >&2
exit 1
SH
chmod +x "$scratch/bsd/sed"
if PATH="$scratch/bsd:$PATH" bash -c 'prog=probe; . systest/lib.sh' >"$scratch/gnu.out" 2>&1; then
  bad "lib.sh accepted a sed that is not GNU's"
else
  code=$?
  if [ "$code" = 127 ] && grep -q 'GNU sed' "$scratch/gnu.out"; then
    ok "exit 127, naming GNU sed"
  else
    bad "exit $code without naming GNU sed: $(cat "$scratch/gnu.out")"
  fi
fi

step "a timeout is held to what it does, not to the name its --version gives"
mkdir "$scratch/uutils" "$scratch/nokill"
real_timeout="$(command -v timeout)"
cat >"$scratch/uutils/timeout" <<SH
#!/bin/sh
[ "\$1" = --version ] && { echo "timeout (uutils coreutils) 0.10.0"; exit 0; }
exec "$real_timeout" "\$@"
SH
cat >"$scratch/nokill/timeout" <<'SH'
#!/bin/sh
echo "timeout: unrecognized option '$1'" >&2
exit 125
SH
chmod +x "$scratch/uutils/timeout" "$scratch/nokill/timeout"
if PATH="$scratch/uutils:$PATH" bash -c 'prog=probe; . systest/lib.sh' >"$scratch/uutils.out" 2>&1; then
  ok "a timeout that names uutils and works is accepted"
else
  bad "lib.sh refused a working timeout by its name: $(cat "$scratch/uutils.out")"
fi
if PATH="$scratch/nokill:$PATH" bash -c 'prog=probe; . systest/lib.sh' >"$scratch/nokill.out" 2>&1; then
  bad "lib.sh accepted a timeout without --kill-after"
else
  code=$?
  if [ "$code" = 127 ] && grep -q 'timeout that takes --kill-after' "$scratch/nokill.out"; then
    ok "exit 127, naming the timeout"
  else
    bad "exit $code without naming the timeout: $(cat "$scratch/nokill.out")"
  fi
fi

# ── lib.sh: the caller's LIAR_ variables ─────────────────────────────────────────────
step "lib.sh clears every LIAR_ variable and keeps LIAR, the binary under test"
left="$(LIAR=./liar LIAR_PORT=1 LIAR_CLOCK=real LIAR_VAR_x=1 bash -c 'prog=probe; . systest/lib.sh; env | grep "^LIAR" | sort' 2>&1)" || true
if [ "$left" = "LIAR=./liar" ]; then
  ok "only LIAR is left of the caller's environment"
else
  bad "a script sourcing lib.sh still sees: $left"
fi

# ── lib.sh: unrunnable_scripts ───────────────────────────────────────────────────────
step "a script something runs by name is executable in git; one only sourced or given to sh need not be"
if [ -z "$(unrunnable_scripts .)" ]; then
  ok "every script this repository runs by name is mode 100755"
else
  bad "scripts run by name that are not 100755 in git: $(unrunnable_scripts . | tr '\n' ' ')"
fi
modes="$scratch/modes"
mkdir -p "$modes/systest" "$modes/scripts"
printf 'check:\n    ./systest/run.sh\n    sh scripts/given.sh\n' >"$modes/justfile"
printf '#!/bin/sh\n. systest/lib.sh\nscripts/inner.sh\n' >"$modes/systest/run.sh"
printf '# sourced\n' >"$modes/systest/lib.sh"
printf '#!/bin/sh\n' >"$modes/scripts/inner.sh"
printf '#!/bin/sh\n' >"$modes/scripts/given.sh"
printf '#!/bin/sh\n# ./scripts/unmentioned.sh\n' >"$modes/scripts/unmentioned.sh"
git -C "$modes" init -q
git -C "$modes" add .
# All five are 644. run.sh and inner.sh are run by name; lib.sh is sourced, given.sh goes to sh
# and unmentioned.sh is only named in a comment, so those three are not wanted.
got="$(unrunnable_scripts "$modes" | sort | tr '\n' ' ')"
if [ "$got" = "scripts/inner.sh systest/run.sh " ]; then
  ok "the two planted 644 scripts run by name are named; a sourced one, one given to sh and one named in a comment are not"
else
  bad "unrunnable_scripts named: $got, want: scripts/inner.sh systest/run.sh"
fi
git -C "$modes" update-index --chmod=+x systest/run.sh scripts/inner.sh
if [ -z "$(unrunnable_scripts "$modes")" ]; then
  ok "the same two, executable in the index, are not named"
else
  bad "still named after chmod +x: $(unrunnable_scripts "$modes" | tr '\n' ' ')"
fi

# ── docs-built.sh ──────────────────────────────────────────────────────────────────────────
step "docs-built.sh fails on a link that leaves the docs, and pins the links to liar's code to the ref it is built for"
built="$scratch/built"
mkdir -p "$built"
cat >"$built/index.html" <<'HTML'
<html><body><h1 id="top">t</h1>
<a href="https://github.com/ph-s/liar/blob/main/go.mod#L1">go.mod</a>
<a href="https://github.com/ph-s/liar/tree/main/examples">the examples</a>
<a href="#top">top</a>
<!-- liar:write liar.jsonnet -->
<pre><code class="language-jsonnet">{}</code></pre>
</body></html>
HTML
# A page with no link to the code, which the rewrite passes over.
echo '<html><body><a href="index.html">back</a></body></html>' >"$built/other.html"
if DOCS_REF=abc123 ./systest/docs-built.sh "$built" >"$scratch/docs-built.out" 2>&1; then
  ok "docs-built.sh passed over the fixture"
else
  bad "docs-built.sh failed: $(tail -5 "$scratch/docs-built.out")"
fi
if grep -qF 'href="https://github.com/ph-s/liar/blob/abc123/go.mod#L1"' "$built/index.html" &&
  grep -qF 'href="https://github.com/ph-s/liar/tree/abc123/examples"' "$built/index.html"; then
  ok "the links to the code now name the ref"
else
  bad "the links were not rewritten: $(grep github "$built/index.html")"
fi
sed -i 's#<a href="\#top">#<a href="../README.md\#marker">the front page</a> &#' "$built/index.html"
if ./systest/docs-built.sh "$built" >"$scratch/docs-built.out" 2>&1; then
  bad "docs-built.sh accepted a link that leaves the docs"
elif grep -qF 'which is not published' "$scratch/docs-built.out"; then
  ok "a link that leaves the docs fails, saying why"
else
  bad "docs-built.sh failed without saying why: $(tail -5 "$scratch/docs-built.out")"
fi

step "docs-built.sh follows a redirect page to the page that holds a link's #anchor"
redir="$scratch/redir"
mkdir -p "$redir"
cat >"$redir/index.html" <<'HTML'
<html><body><h2 id="install">Install</h2>
<a href="README.html#install">the introduction</a>
<!-- liar:write liar.jsonnet -->
<pre><code class="language-jsonnet">{}</code></pre>
</body></html>
HTML
cat >"$redir/README.html" <<'HTML'
<html><head><meta http-equiv="refresh" content="0; URL=index.html"></head><body></body></html>
HTML
if ./systest/docs-built.sh "$redir" >"$scratch/docs-built.out" 2>&1; then
  ok "a link to a redirect page with an anchor the target holds passes"
else
  bad "docs-built.sh failed on a redirect: $(tail -5 "$scratch/docs-built.out")"
fi
sed -i 's/README.html#install/README.html#nosuchanchor/' "$redir/index.html"
if ./systest/docs-built.sh "$redir" >"$scratch/docs-built.out" 2>&1; then
  bad "docs-built.sh accepted an anchor the redirect's target lacks"
elif grep -qF 'has no #nosuchanchor' "$scratch/docs-built.out"; then
  ok "an anchor the redirect's target lacks fails, naming it"
else
  bad "docs-built.sh failed without naming the anchor: $(tail -5 "$scratch/docs-built.out")"
fi

# ── llms-txt.sh ──────────────────────────────────────────────────────────────────────
step "llms-txt.sh holds llms.txt to the chapters of SUMMARY.md, in their order"
mkdir "$scratch/llms"
cat >"$scratch/llms/SUMMARY.md" <<'MD'
# Summary

[Introduction](README.md)

# Learn

- [Getting started](getting-started.md)
- [A guide](guides/one.md)
MD
cat >"$scratch/llms/ok.txt" <<'TXT'
# liar

> A summary.

## Learn

- [Introduction](index.html): the start
- [Getting started](getting-started.html): a mock in minutes
- [A guide](guides/one.html): one job
TXT
if ./systest/llms-txt.sh "$scratch/llms/SUMMARY.md" "$scratch/llms/ok.txt" >"$scratch/llms.out" 2>&1; then
  ok "an llms.txt that lists every chapter, in order, passes"
else
  bad "llms-txt.sh failed on a matching llms.txt: $(cat "$scratch/llms.out")"
fi
grep -v 'guides/one' "$scratch/llms/ok.txt" >"$scratch/llms/missing.txt"
if ./systest/llms-txt.sh "$scratch/llms/SUMMARY.md" "$scratch/llms/missing.txt" >"$scratch/llms.out" 2>&1; then
  bad "llms-txt.sh accepted an llms.txt that leaves out a chapter"
elif grep -qF 'guides/one.html' "$scratch/llms.out"; then
  ok "an llms.txt that leaves out a chapter fails, naming it"
else
  bad "llms-txt.sh failed without naming the chapter: $(cat "$scratch/llms.out")"
fi

finish
