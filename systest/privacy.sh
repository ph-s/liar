#!/usr/bin/env bash
# Holds the binary to what the privacy page of the docs promises: liar reaches another server only when a
# proxy route or a send says so, or when liar import or liar test --coverage --spec is handed a
# spec's URL. Two checks, and each finds what the other misses. The second traces both of those
# runs against a spec served on loopback.
#
# The first lists every third-party package ./cmd/liar links, on any OS a release targets, that
# imports a package able to open a connection or start a process, and compares the list with
# systest/privacy-deps.txt, which says of each why it sends nothing. A new module, or a new
# import in a known one, fails here until someone has read it.
#
# The second runs every command but help and completion, which print text and nothing else,
# under strace, and fails on a connection to anything but loopback, or a DNS query to any
# address (a resolver can listen on 127.0.0.53, so loopback does not excuse port 53). Binding a
# listener is not reaching out, so bind is logged but never fails the run.
#
# Linux only: strace is the tracer. `just privacy` and CI's privacy job run it. It is not part
# of `just systest`, which a machine without strace can run.
#
#   ./systest/privacy.sh
#   LIAR=./liar ./systest/privacy.sh
set -euo pipefail

cd "$(dirname "$0")/.."
prog=privacy
# shellcheck source=systest/lib.sh
. systest/lib.sh

need go awk diff cmp curl timeout strace pkill
resolve_liar
repo="$PWD"
allowed=systest/privacy-deps.txt
[ -f "$allowed" ] || die "$allowed not found"

dir="$(mktemp -d)"
tracer=""
specs=""
cleanup() {
  [ -z "$tracer" ] || pkill -KILL -P "$tracer" 2>/dev/null || true
  [ -z "$specs" ] || kill -KILL "$specs" 2>/dev/null || true
  rm -rf "$dir"
}
trap cleanup EXIT
logs="$dir/logs"
mkdir -p "$logs" "$dir/mock" "$dir/import" "$dir/import-url" "$dir/spec"

step "every linked package that could reach the network is one $allowed explains"
# The packages a binary links differ by GOOS and by GOARCH (golang.org/x/sys/cpu links
# golang.org/x/sys/windows on windows/arm64 only), so each platform liar is released for is
# listed and the union compared. With GOARCH left to the host, an arm64 and an amd64 machine disagree.
for os in linux darwin windows; do
  for arch in amd64 arm64; do
    GOOS="$os" GOARCH="$arch" go list -deps \
      -f '{{if not .Standard}}{{.ImportPath}}{{range .Imports}} {{.}}{{end}}{{end}}' ./cmd/liar
  done
done | awk '
  $1 !~ /^github\.com\/ph-s\/liar/ {
    hits = ""
    for (i = 2; i <= NF; i++)
      if ($i ~ /^(net|net\/http|net\/rpc|net\/smtp|crypto\/tls|os\/exec)$/) hits = hits " " $i
    if (hits != "") print $1 ":" hits
  }' | sort -u >"$dir/deps.got"
grep -v '^#' "$allowed" | sed '/^[[:space:]]*$/d' | sort -u >"$dir/deps.want"
if diff "$dir/deps.want" "$dir/deps.got" >"$dir/deps.diff"; then
  ok "$(wc -l <"$dir/deps.got") packages"
else
  bad "what ./cmd/liar links is not what $allowed lists (< a line the binary no longer links, > a package or an import nobody has read):"
  sed 's/^/        /' "$dir/deps.diff" >&2
fi

# traced <name> <args...>: runs liar under strace, its network syscalls in $logs/<name>.
traced() {
  local name="$1"
  shift
  timeout --kill-after=5 20 strace -f -qq -e trace=connect,sendto,sendmsg,bind \
    -o "$logs/$name" "$LIAR" "$@" >"$dir/$name.out" 2>&1 </dev/null || true
}

# A proxy in the environment, as a company network sets one, past loopback: liar sends through
# it only what a proxy route, a send or an import of a URL asks for, and none past loopback does
# here, so a connection to it is one the trace below fails on.
export HTTP_PROXY=http://192.0.2.1:3128 HTTPS_PROXY=http://192.0.2.1:3128 NO_PROXY=

cd "$dir/mock"
traced version version
traced docs docs
traced init-list init
traced init init minimal
traced routes routes
printf '{ a: std.native("uuid")("seed"), b: std.extVar("x") }\n' >eval.jsonnet
traced eval eval eval.jsonnet
traced check check --json
mkdir -p tests
printf '%s\n' '{"tests":[{"name":"one user is served","steps":[{"method":"GET","path":"/users/1","status":200}]}]}' >tests/users.test.json
traced test test
# Into the scratch directory, never into the tree.
traced export-skill export skill "$dir/export/skill"
traced export-libs export libs "$dir/export/lib"
(cd "$dir/import" && traced import import "$repo/testdata/openapi/petstore3/openapi.yaml")

# liar import of a URL, served on loopback by a liar outside the trace: the one GET it makes
# must go there direct, not through the proxy above.
cp "$repo/testdata/openapi/petstore3/openapi.yaml" "$dir/spec/"
printf '%s\n' "{ '/openapi.yaml': { GET: { headers: { 'Content-Type': 'application/yaml' }, body: importstr 'openapi.yaml' } } }" >"$dir/spec/liar.jsonnet"
"$LIAR" serve --port 0 "$dir/spec/liar.jsonnet" >"$dir/spec.out" 2>&1 </dev/null &
specs=$!
spec_port="$(wait_port "the spec server" "$specs" "$dir/spec.out")"
(cd "$dir/import-url" && traced import-url import "http://127.0.0.1:$spec_port/openapi.yaml")
# liar test --coverage of a URL, in the mock the first import wrote: it fetches the spec as
# liar import does, so its one GET must go to loopback direct too.
(cd "$dir/import" && traced test-url test --coverage --spec "http://127.0.0.1:$spec_port/openapi.yaml")
kill -INT "$specs" 2>/dev/null || true
wait "$specs" || true
specs=""

# liar serve under strace in the background, on a port the system picks.
strace -f -qq -e trace=connect,sendto,sendmsg,bind -o "$logs/serve" \
  "$LIAR" serve --port 0 >"$dir/serve.out" 2>&1 </dev/null &
tracer=$!
port="$(wait_port "liar serve under strace" "$tracer" "$dir/serve.out")"
curl -s -o /dev/null "http://127.0.0.1:$port/"
curl -s -o /dev/null "http://127.0.0.1:$port/users/1"
# A second serve on the taken port asks it whether a liar holds it: the one request liar
# makes on its own, which must stay on loopback.
traced serve-taken serve --port "$port"
# An interrupt to the traced liar, not to strace, so strace sees it exit.
pkill -INT -P "$tracer" || true
wait "$tracer" || true
tracer=""

printf '%s\n' \
  '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"trace","version":"1"}}}' \
  '{"jsonrpc":"2.0","method":"notifications/initialized"}' \
  '{"jsonrpc":"2.0","id":2,"method":"tools/list"}' \
  '{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"routes","arguments":{}}}' \
  >"$dir/mcp.in"
timeout --kill-after=5 20 strace -f -qq -e trace=connect,sendto,sendmsg,bind -o "$logs/mcp" \
  "$LIAR" mcp <"$dir/mcp.in" >"$dir/mcp.out" 2>&1 || true
cd "$repo"

step "no command connects past loopback or asks a resolver"
for log in "$logs"/*; do
  name="$(basename "$log")"
  past="$(grep -E '(connect|sendto|sendmsg)\(' "$log" |
    grep -E 'AF_INET6?' |
    grep -vE 'inet_addr\("127\.|"::1"|"::ffff:127\.' || true)"
  dns="$(grep -E '(connect|sendto|sendmsg)\(.*htons\(53\)' "$log" || true)"
  out="$(printf '%s\n%s\n' "$past" "$dns" | sed '/^$/d' | sort -u)"
  if [ -n "$out" ]; then
    bad "$name: reached past loopback"
    printf '%s\n' "$out" | cut -c1-200 | sed 's/^/        /' >&2
  else
    ok "$name: $(grep -cE '(connect|sendto|sendmsg)\(' "$log" || true) connect/send, $(grep -c 'bind(' "$log" || true) bind, all loopback"
  fi
done

# An empty trace reads as "sent nothing", so the run has to show that strace recorded what liar
# did and that the two commands with something to exercise were exercised.
step "the trace saw the commands do what they were run for"
if grep -q 'bind(' "$logs/serve"; then
  ok "strace recorded liar serve binding its listener"
else
  bad "strace recorded no bind for liar serve, so an empty trace proves nothing: $(head -c 300 "$dir/serve.out")"
fi
if grep -q '"id":3' "$dir/mcp.out"; then
  ok "liar mcp answered the routes tool call"
else
  bad "liar mcp gave no answer to the routes tool call, so the session was not exercised"
fi
if cmp -s "$dir/import-url/spec/openapi.yaml" "$repo/testdata/openapi/petstore3/openapi.yaml" &&
  grep -q "htons($spec_port)" "$logs/import-url"; then
  ok "liar import fetched the spec from its URL and kept it"
else
  bad "liar import of a URL fetched nothing, so its trace proves nothing: $(head -c 300 "$dir/import-url.out")"
fi
if grep -qE '^tests: ([0-9]+) of \1 passed$' "$dir/test-url.out" &&
  grep -q '^coverage: ' "$dir/test-url.out" &&
  grep -q "htons($spec_port)" "$logs/test-url"; then
  ok "liar test --coverage fetched the spec from its URL and ran the mock's tests against it"
else
  bad "liar test --coverage of a URL fetched nothing or passed no test, so its trace proves nothing: $(head -c 300 "$dir/test-url.out")"
fi
if grep -q '"valid": true' "$dir/check.out"; then
  ok "liar check loaded the router and found it valid"
else
  bad "liar check did not find the router valid, so its trace proves nothing: $(head -c 300 "$dir/check.out")"
fi
if grep -q 'tests: 1 of 1 passed' "$dir/test.out"; then
  ok "liar test ran the mock's test and it passed"
else
  bad "liar test did not pass the mock's one test, so its trace proves nothing: $(head -c 300 "$dir/test.out")"
fi
if cmp -s "$dir/docs.out" "$dir/export/skill/SKILL.md" && [ -s "$dir/export/lib/liar/VERSION" ]; then
  ok "liar export wrote the skill and the libraries into the scratch directory"
else
  bad "liar export wrote no skill or no libraries, so its traces prove nothing: $(head -c 300 "$dir/export-skill.out") $(head -c 300 "$dir/export-libs.out")"
fi
if grep -q 'already serving there' "$dir/serve-taken.out"; then
  ok "the second liar serve asked the first who holds the port"
else
  bad "the second liar serve did not ask who holds the port: $(head -c 300 "$dir/serve-taken.out")"
fi
finish
