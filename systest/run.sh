#!/usr/bin/env bash
# System tests for this repository's served artifacts: examples/. Go tests
# cover liar itself and are what `just check` runs; this covers what
# liar serves.
#
# Hurl is this repository's runner and nothing more: it is not part of the
# product, is installed only in the devcontainer and CI, and `just check` never
# depends on it. Any HTTP client would do the same job.
#
#   ./systest/run.sh                 # all suites
#   ./systest/run.sh minimal         # one suite
#   LIAR=./liar ./systest/run.sh     # a binary other than `liar` on PATH
set -euo pipefail

cd "$(dirname "$0")/.."
prog=systest
# shellcheck source=systest/lib.sh
. systest/lib.sh

if ! command -v hurl >/dev/null 2>&1; then
  echo "systest: hurl not found on PATH. The devcontainer image has it; without one, scripts/install-tool.sh hurl <dir> puts it in a directory on PATH" >&2
  exit 127
fi
# liar import writes into the folder it runs in, and this script changes folder, so the
# binary is made absolute first.
resolve_liar

# One line per suite: <name>, the router to serve, and any extra `liar serve`
# flags. systest/<name>.hurl is the suite; --port / --no-reload / -q are added below.
# A router written import:<spec> is the mock `liar import <spec>` writes into an
# empty folder, served from there.
# A flag naming {{upstream}} gets the base URL of a second liar started first,
# serving $upstream_router over --tls: a server with a certificate nobody
# trusts, which is what a proxy route most often forwards to.
upstream_router=examples/minimal/liar.jsonnet
# A suite whose Hurl file names {{listener}} gets the base URL of another liar, started first,
# serving $listener_router: it keeps every request sent to it, so the suite reads what a route's
# `send` delivered from that liar's /_liar/store. The listener is the test's own, on loopback.
listener_router=testdata/routers/listener.jsonnet
suites=(
  "minimal    examples/minimal/liar.jsonnet"
  "static     examples/static/liar.jsonnet"
  "status        examples/status/liar.jsonnet"
  "static-status examples/static-status/liar.jsonnet"
  "auth-apikey   examples/auth-apikey/liar.jsonnet"
  "auth-basic    examples/auth-basic/liar.jsonnet"
  "auth-bearer   examples/auth-bearer/liar.jsonnet"
  "auth-jwt      examples/auth-jwt/liar.jsonnet"
  "validate      examples/validate/liar.jsonnet"
  "component-test examples/component-test/liar.jsonnet"
  "proxy         examples/proxy/liar.jsonnet --var frontend={{upstream}}"
  "echo          examples/echo/liar.jsonnet"
  "llm-frontend  examples/llm-frontend/liar.jsonnet"
  "crud          examples/crud/liar.jsonnet"
  "store         examples/crud/liar.jsonnet"
  "reserved      testdata/routers/reserved-declared.jsonnet"
  "rejected      testdata/routers/rejected.jsonnet"
  "authority     testdata/routers/authority.jsonnet"
  "import        import:testdata/openapi/petstore3/openapi.yaml"
  "import-stateful import:testdata/openapi/stateful-paths/openapi.yaml"
  "import-sorts  import:testdata/openapi/stateful-sorts/openapi.yaml"
  "import-callbacks import:testdata/openapi/callbacks/openapi.yaml"
  "import-errors import:testdata/openapi/errors-shared/openapi.yaml"
  "import-orders import:testdata/openapi/orders/openapi.yaml"
  "import-32     import:testdata/openapi/features32/openapi.yaml"
)

# Every suite file has a row, or it would never run and nothing would say so.
for f in systest/*.hurl; do
  name="$(basename "$f" .hurl)"
  listed=0
  for entry in "${suites[@]}"; do
    read -r row _ <<<"$entry"
    [ "$row" = "$name" ] && listed=1
  done
  if [ "$listed" = 0 ]; then
    echo "systest: $f has no row in the suites table in systest/run.sh, so it would never run" >&2
    exit 1
  fi
done

want="${1:-}"
srv=""
up=""
lis=""
# Every log and every imported mock goes in here, so one rm on exit covers a wait that
# failed halfway as much as a clean run.
scratch="$(mktemp -d)"
cleanup() {
  [ -n "$srv" ] && kill "$srv" 2>/dev/null || true
  [ -n "$up" ] && kill "$up" 2>/dev/null || true
  [ -n "$lis" ] && kill "$lis" 2>/dev/null || true
  rm -rf "${scratch:?}"
}
trap cleanup EXIT

for entry in "${suites[@]}"; do
  read -r name router rest <<<"$entry"
  [ -n "$want" ] && [ "$want" != "$name" ] && continue

  if [[ "$rest" == *"{{upstream}}"* ]]; then
    uplog="$scratch/upstream.log"
    "$LIAR" serve "$upstream_router" --tls --port 0 --no-reload -q >"$uplog" 2>&1 &
    up=$!
    upport="$(wait_port "$name upstream" "$up" "$uplog")" || exit 1
    rest="${rest//\{\{upstream\}\}/https://127.0.0.1:$upport}"
  fi

  if [[ "$router" == import:* ]]; then
    spec="$PWD/${router#import:}"
    imported="$scratch/import-$name"
    mkdir "$imported"
    if ! (cd "$imported" && "$LIAR" import "$spec" >/dev/null); then
      echo "systest: $name: liar import $spec failed" >&2
      exit 1
    fi
    router="$imported/liar.jsonnet"
  fi

  listener=()
  if grep -q '{{listener}}' "systest/$name.hurl"; then
    lislog="$scratch/listener.log"
    "$LIAR" serve "$listener_router" --port 0 --no-reload -q >"$lislog" 2>&1 &
    lis=$!
    lisport="$(wait_port "$name listener" "$lis" "$lislog")" || exit 1
    listener=(--variable "listener=http://127.0.0.1:$lisport")
  fi

  log="$scratch/$name.log"
  # shellcheck disable=SC2086  # $rest is a deliberate flag list
  "$LIAR" serve "$router" $rest --port 0 --no-reload -q >"$log" 2>&1 &
  srv=$!
  port="$(wait_port "$name" "$srv" "$log")" || exit 1

  echo "── $name ($router $rest) on :$port"
  hurl --test --variable "host=http://127.0.0.1:$port" "${listener[@]}" "systest/$name.hurl" || bad "$name: hurl failed"

  kill "$srv" 2>/dev/null || true
  wait "$srv" 2>/dev/null || true
  srv=""
  if [ -n "$up" ]; then
    kill "$up" 2>/dev/null || true
    wait "$up" 2>/dev/null || true
    up=""
  fi
  if [ -n "$lis" ]; then
    kill "$lis" 2>/dev/null || true
    wait "$lis" 2>/dev/null || true
    lis=""
  fi
done

finish
