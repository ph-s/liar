#!/usr/bin/env bash
# System tests for `liar mcp` and the traffic tap its log tool reads. This drives the real
# binary the way an MCP client does: one JSON-RPC message per line on its stdin, answers read off
# its stdout, while the requests it records come from processes that know nothing of the session.
# It covers what a Go test cannot: a separate process on real stdio, a curl at the base URL the
# routes tool hands out, more requests than the ring holds, stdout carrying nothing but the
# protocol, and the process ending when its stdin closes, after answering what it read. Go tests hold each tool to its CLI twin
# (cmd/liar) and the ring under -race (internal/server).
#
# bash holds the session open over two FIFOs, curl fires the requests, jq builds and judges the
# messages.
#
#   ./systest/tap.sh
#   LIAR=./liar ./systest/tap.sh
set -euo pipefail

cd "$(dirname "$0")/.."
prog=tap
# shellcheck source=systest/lib.sh
. systest/lib.sh

need curl jq mkfifo cmp
resolve_liar

scratch="$(mktemp -d)"
pids=()
cleanup() {
  exec 3>&- 4<&-
  for p in "${pids[@]}"; do kill "$p" 2>/dev/null || true; done
  for p in "${pids[@]}"; do wait "$p" 2>/dev/null || true; done
  rm -rf "$scratch"
}
trap cleanup EXIT

expect() { # <what> <expected> <actual>
  if [ "$2" = "$3" ]; then ok "$1"; else bad "$1 (got $3, want $2)"; fi
}

# The tap's size is a constant, server.TapSize; the retention check is written
# against it and says so if it ever changes.
N=200

cat >"$scratch/liar.jsonnet" <<'EOF'
{
  '/ok': { GET: { body: { ok: true } } },
  '/echo': { POST(req): { body: req.body } },
  '/bug': { GET: { body: (1 / 0) } },
  // A stream whose chunks wait longer than the 20 ms timeout below, which bounds evaluation only.
  '/stream': {
    GET: {
      headers: { 'Content-Type': 'text/event-stream' },
      stream: [{ data: 'one' }, { data: { n: 2 }, delay: 30 }, { data: '[DONE]', delay: 30 }],
    },
  },
  // A stream that stays open far longer than a test, until its client goes.
  '/stream-open': { GET: { headers: { 'Content-Type': 'text/plain' }, stream: [{ data: 'one' }, { data: 'two', delay: 300000 }] } },
  // A trace past the 64 KiB the log keeps of one.
  '/trace-long': { GET: { body: std.trace(std.join('', std.makeArray(70000, function(i) 't')), 'ok') } },
  // Finite, and slow enough that a 20 ms timeout always fires first.
  '/slow': {
    GET(req): {
      body: {
        sum: std.foldl(
          function(acc, i) acc + std.foldl(function(a, j) a + j, std.range(1, 1000), 0),
          std.range(1, 400),
          0,
        ),
      },
    },
  },
}
EOF
cat >"$scratch/broken.jsonnet" <<'EOF'
{ '/x': { GET: { body: undefined_name } } }
EOF
# A router with Express habits: it loads and serves, and warns about both.
cat >"$scratch/express.jsonnet" <<'EOF'
{
  '/u/:id': { get: { body: 'x' } },
  '/cache/{key}': { PURGE: { status: 204, body: null } },
}
EOF

# The session's stdout lines that were not a JSON-RPC 2.0 message. Anything else on stdout
# (a log line, a trace) would corrupt the stream a client parses.
stray=0

# session <name> <router> [reload] <flags...>: starts `liar mcp` with its stdin on fd 3 and its
# stdout on fd 4, runs the handshake (its answer in $init), and sets $mcp_pid and $base, the URL
# the routes tool reports. The mock is frozen with --no-reload unless the word reload comes first.
session() {
  local name="$1" router="$2"
  local -a reload=(--no-reload)
  shift 2
  if [ "${1:-}" = reload ]; then
    reload=()
    shift
  fi
  mkfifo "$scratch/$name.in" "$scratch/$name.out"
  "$LIAR" mcp "$router" "${reload[@]}" "$@" <"$scratch/$name.in" >"$scratch/$name.out" 2>"$scratch/$name.log" &
  mcp_pid=$!
  pids+=("$mcp_pid")
  exec 3>"$scratch/$name.in" 4<"$scratch/$name.out"
  id=0
  rpc initialize '{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"tap.sh","version":"0"}}' ||
    {
      echo "tap: $name: no answer to initialize"
      cat "$scratch/$name.log"
      exit 1
    }
  init="$reply"
  jq -cn '{jsonrpc: "2.0", method: "notifications/initialized"}' >&3
  tool routes '{}'
  base="$(jq -r .baseURL <<<"$out")"
  log="$scratch/$name.log"
}

# end_session: closes the session's stdin, which is how a client ends it, and waits for the
# process; its exit status is in $status.
end_session() {
  exec 3>&-
  status=0
  wait "$mcp_pid" || status=$?
  exec 4<&-
}

# rpc <method> <params>: sends one request and sets $reply to the answer with its id.
rpc() {
  id=$((id + 1))
  jq -cn --arg m "$1" --argjson p "$2" --argjson id "$id" '{jsonrpc: "2.0", id: $id, method: $m, params: $p}' >&3
  local line
  while IFS= read -r -t 10 line <&4; do
    if ! jq -e '.jsonrpc == "2.0"' >/dev/null 2>&1 <<<"$line"; then
      stray=$((stray + 1))
      continue
    fi
    if [ "$(jq -r '.id // empty' <<<"$line")" = "$id" ]; then
      reply="$line"
      return 0
    fi
  done
  reply='{}'
  return 1
}

# tool <name> <arguments>: calls a tool and sets $out to its structured result, $is_error to
# whether the result is a tool error.
tool() {
  rpc tools/call "$(jq -cn --arg n "$1" --argjson a "$2" '{name: $n, arguments: $a}')" || bad "no answer to $1 within 10 s"
  out="$(jq -c '.result.structuredContent' <<<"$reply")"
  is_error="$(jq '.result.isError // false' <<<"$reply")"
}

# logread [arguments]: the log tool, by default with no cursor.
logread() {
  local args='{}'
  [ "$#" -eq 0 ] || args="$1"
  tool log "$args"
}

# ────────────────────────────────────────────────────────────────────────────
step "the handshake: the instructions lead with this session's mock, then are what liar docs prints, and five tools"
session retention "$scratch/liar.jsonnet" -q
jq -j '.result.instructions' <<<"$init" >"$scratch/instructions"
"$LIAR" docs >"$scratch/docs"
# What comes before liar docs' text is the session's preface; the rest must be that text exactly.
docs_bytes="$(wc -c <"$scratch/docs")"
all_bytes="$(wc -c <"$scratch/instructions")"
head -c "$((all_bytes - docs_bytes))" "$scratch/instructions" >"$scratch/preface"
if tail -c "$docs_bytes" "$scratch/instructions" | cmp -s - "$scratch/docs"; then ok "initialize's instructions end with liar docs, byte for byte"; else bad "initialize's instructions do not end with liar docs"; fi
for says in "already running" "$scratch/liar.jsonnet" "at $base " "on every save" "Do not start liar serve" "pkill liar" "this MCP server's own process" "call the log tool" "do not need to write a listener"; do
  if grep -qF -- "$says" "$scratch/preface"; then ok "  and lead with a preface that says: $says"; else bad "the preface before liar docs does not say '$says': $(head -c 400 "$scratch/preface")"; fi
done
expect "the server names itself liar" '"liar"' "$(jq -c '.result.serverInfo.name' <<<"$init")"
rpc tools/list '{}' || bad "no answer to tools/list"
expect "routes, log, store, test and docs, and nothing else" '["docs","log","routes","store","test"]' "$(jq -c '[.result.tools[].name] | sort' <<<"$reply")"
expect "  store, alone, is marked destructive, for its reset" '["store"]' "$(jq -c '[.result.tools[] | select(.annotations.destructiveHint == true) | .name]' <<<"$reply")"

tool docs '{"topic": "router"}'
"$LIAR" docs router >"$scratch/docs-router"
jq -j '.text' <<<"$out" >"$scratch/docs-router.mcp"
if cmp -s "$scratch/docs-router" "$scratch/docs-router.mcp"; then ok "the docs tool's router topic is liar docs router, byte for byte"; else bad "the docs tool's router topic differs from liar docs router"; fi
tool docs '{"topic": "nope"}'
if [ "$is_error" = true ]; then ok "the docs tool errors on an unknown topic"; else bad "the docs tool did not error on an unknown topic"; fi
tool test '{}'
expect "the test tool on a router with no tests/ is no tool error" false "$is_error"
expect "  and is not done" false "$(jq '.done' <<<"$out")"
if jq -e '.summary | contains("holds no test")' >/dev/null <<<"$out"; then ok "  and says there is no test"; else bad "the test tool does not say there is no test: $out"; fi
tool test '{"coverage": true}'
expect "the test tool with coverage on a router no import wrote is a tool error" true "$is_error"
if jq -e '.error | contains("liar test --coverage --spec <spec>")' >/dev/null <<<"$out"; then ok "  that names liar test --coverage --spec <spec>"; else bad "the test tool's error does not name liar test --coverage --spec <spec>: $out"; fi
tool routes '{}' # restores $out to the routes answer session() left it as, for the next step

# ────────────────────────────────────────────────────────────────────────────
step "routes is liar routes, and its base URL is the mock"
"$LIAR" routes "$scratch/liar.jsonnet" | awk '{ print $1, $2 }' >"$scratch/routes.cli"
jq -r '.routes[] | "\(.method) \(.pattern)"' <<<"$out" >"$scratch/routes.mcp"
if cmp -s "$scratch/routes.cli" "$scratch/routes.mcp"; then ok "the same $(wc -l <"$scratch/routes.cli") rows, in the same order"; else bad "routes differs from liar routes: $(diff "$scratch/routes.cli" "$scratch/routes.mcp" | tr '\n' ' ')"; fi
case "$base" in
  http://127.0.0.1:[0-9]*) ok "a loopback base URL, $base" ;;
  *) bad "base URL '$base' is not on loopback" ;;
esac
if grep -q "^liar: listening on ${base#http://}\$" "$log"; then ok "  where stderr says the mock listens"; else bad "stderr does not say the mock listens on ${base#http://}"; fi
expect "  and it answers" 200 "$(curl -s -o /dev/null -w '%{http_code}' "$base/ok")"
expect "  a router with nothing to warn about carries an empty warnings list" '[]' "$(jq -c '.warnings' <<<"$out")"

# ────────────────────────────────────────────────────────────────────────────
step "a request from a process outside the session is in the log"
logread
expect "the log holds that one request" 1 "$(jq '.entries | length' <<<"$out")"
logread '{"after":1}'
expect "after its cursor, nothing" '{"cursor":1,"dropped":0,"entries":[],"open":[]}' "$(jq -cS . <<<"$out")"
curl -s -o /dev/null "$base/ok?from=curl"
logread '{"after":1}'
got="$out"
expect "one more request, one more entry" 1 "$(jq '.entries | length' <<<"$got")"
expect "  its target" '"/ok?from=curl"' "$(jq -c '.entries[0].path' <<<"$got")"
expect "  answered 200 by the router" 200 "$(jq '.entries[0].status' <<<"$got")"
case "$(jq -r '.entries[0].request.headers["User-Agent"][0]' <<<"$got")" in
  curl/*) ok "  carrying the headers curl sent" ;;
  *) bad "the entry does not carry curl's own User-Agent" ;;
esac
logread
expect "reading the log is not a request the mock answered" 2 "$(jq '.entries | length' <<<"$out")"

# ────────────────────────────────────────────────────────────────────────────
step "fire more than the ring holds: only the newest $N remain, in order"
urls=()
for i in $(seq 3 $((N + 30))); do urls+=("$base/ok?n=$i"); done
curl -s "${urls[@]}" >/dev/null # one process, one connection, in order
logread
got="$out"
total=$((N + 30))
expect "the cursor counts every request ever answered" "$total" "$(jq .cursor <<<"$got")"
expect "exactly $N are held" "$N" "$(jq '.entries | length' <<<"$got")"
expect "the oldest held is number 31" '"/ok?n=31"' "$(jq -c '.entries[0].path' <<<"$got")"
expect "the newest held is number $total" "\"/ok?n=$total\"" "$(jq -c '.entries[-1].path' <<<"$got")"
expect "their seqs are 31..$total, consecutive and ascending" true "$(jq -c "[.entries[].seq] == [range(31; $((total + 1)))]" <<<"$got")"
expect "no cursor is not told what came before" 0 "$(jq .dropped <<<"$got")"
logread '{"after":0}'
expect "after 0 is told 30 were evicted" 30 "$(jq .dropped <<<"$out")"
logread '{"after":10}'
expect "after 10 is told 20 were" 20 "$(jq .dropped <<<"$out")"
logread '{"after":225}'
expect "after 225 gets the newest 5" '[226,227,228,229,230]' "$(jq -c '[.entries[].seq]' <<<"$out")"
logread '{"after":230}'
expect "after 230 gets nothing and keeps its place" '{"cursor":230,"dropped":0,"entries":[],"open":[]}' "$(jq -cS . <<<"$out")"
tool log '{"after":-1}'
expect "a negative cursor is refused as a tool error" true "$is_error"

# ────────────────────────────────────────────────────────────────────────────
step "closing stdin ends the session and the mock"
retention_base="$base"
end_session
expect "the process exits 0" 0 "$status"
code=0
curl -s -o /dev/null --max-time 2 "$retention_base/ok" || code=$?
expect "and nothing answers at its base URL any more (curl: connection refused)" 7 "$code"

# ────────────────────────────────────────────────────────────────────────────
step "a client that writes every request and closes stdin before reading still gets every answer"
piped="$(
  {
    jq -cn '{jsonrpc: "2.0", id: 1, method: "initialize", params: {protocolVersion: "2025-06-18", capabilities: {}, clientInfo: {name: "tap.sh", version: "0"}}}'
    jq -cn '{jsonrpc: "2.0", method: "notifications/initialized"}'
    jq -cn '{jsonrpc: "2.0", id: 2, method: "tools/call", params: {name: "routes", arguments: {}}}'
    jq -cn '{jsonrpc: "2.0", id: 3, method: "tools/call", params: {name: "log", arguments: {}}}'
  } | timeout 20 "$LIAR" mcp "$scratch/liar.jsonnet" --no-reload -q 2>"$scratch/piped.log"
)" && status=0 || status=$?
expect "the process exits 0" 0 "$status"
# Sorted: the SDK runs tool calls concurrently and JSON-RPC promises no order, so 3 may answer
# before 2. What this step holds is that no call goes unanswered.
expect "  having answered calls 1, 2 and 3, each with a result" '[1,2,3]' "$(jq -sc '[.[] | select(.result) | .id] | sort' <<<"$piped")"
expect "  the routes call with the table" true "$(jq -s '.[] | select(.id == 2) | .result.structuredContent.valid' <<<"$piped")"

# ────────────────────────────────────────────────────────────────────────────
step "every way a request can end is in the log"
session outcomes "$scratch/liar.jsonnet" -q --timeout 20ms
curl -s -o /dev/null "$base/ok"         # 1: 200
curl -s -o /dev/null "$base/nope"       # 2: 404
curl -s -o /dev/null -X POST "$base/ok" # 3: 405
head -c 1200000 /dev/zero | tr '\0' 'x' |
  curl -s -o /dev/null -X POST -H 'Content-Type: text/plain' --data-binary @- "$base/echo"  # 4: 413
curl -s -o /dev/null "$base/bug"                                                            # 5: a config error
curl -s -o /dev/null "$base/slow"                                                           # 6: a timeout
curl -s -o /dev/null -X POST -H 'Content-Type: application/json' -d '{"n":42}' "$base/echo" # 7
curl -s -o /dev/null "$base/stream"                                                         # 8: a stream
logread
got="$out"
row() { jq -c ".entries[$1] | [.status, (.marker // \"\"), .path]" <<<"$got"; }
expect "200 from the router" '[200,"","/ok"]' "$(row 0)"
expect "404" '[404,"not-found","/nope"]' "$(row 1)"
expect "405" '[405,"method-not-allowed","/ok"]' "$(row 2)"
expect "413" '[413,"too-large","/echo"]' "$(row 3)"
expect "the Jsonnet error, as a 500" '[500,"config-error","/bug"]' "$(row 4)"
expect "504" '[504,"timeout","/slow"]' "$(row 5)"
expect "  with no trace: '/slow' never calls std.trace, and the evaluation is fully done by the time it's recorded" '""' "$(jq -c '.entries[5].trace // ""' <<<"$got")"
expect "a 404 reads the body too, here an empty one" '[true,"",0]' "$(jq -c '.entries[1].request | [.bodyRead, .body, .bodyBytes]' <<<"$got")"
expect "the 413's body is cut at the cap, counted up to the 1 MiB limit and marked as going past it" '[4096,1048576,true,true]' \
  "$(jq -c '.entries[3].request | [(.body | length), .bodyBytes, .bodyTruncated, .bodyPastLimit]' <<<"$got")"
expect "a small JSON body is kept whole" '["{\"n\":42}",8,false]' "$(jq -c '.entries[6].request | [.body, .bodyBytes, .bodyTruncated]' <<<"$got")"
expect "the config error carries the verbatim Jsonnet text" true "$(jq '.entries[4].body | contains("RUNTIME ERROR")' <<<"$got")"
expect "a stream longer than --timeout is a 200 from the router" '[200,"","/stream"]' "$(row 7)"
expect "  and the log says how many chunks of how many, and the first and last as sent" \
  '{"chunks":3,"first":"data: one\n\n","firstBytes":11,"last":"data: [DONE]\n\n","lastBytes":14,"written":3}' \
  "$(jq -cS '.entries[7].stream' <<<"$got")"
expect "  a body is not a stream" null "$(jq -c '.entries[0].stream' <<<"$got")"
expect "  and with every stream ended, nothing is open" '[]' "$(jq -c '.open' <<<"$got")"

cursor="$(jq '.cursor' <<<"$got")"
curl -sN "$base/stream-open" >"$scratch/open.out" &
curl_pid=$!
for _ in $(seq 100); do
  [ -s "$scratch/open.out" ] && break
  sleep 0.05
done
logread "{\"after\":$cursor}"
got="$out"
expect "a stream still being written is open, and not an entry" '[0,1]' "$(jq -c '[(.entries | length), (.open | length)]' <<<"$got")"
expect "  with its target, status and route" '["/stream-open",200,"/stream-open"]' "$(jq -c '.open[0] | [.path, .status, .matched.pattern]' <<<"$got")"
expect "  and how far it got" '{"chunks":2,"first":"one","firstBytes":3,"last":"one","lastBytes":3,"written":1}' \
  "$(jq -cS '.open[0].stream' <<<"$got")"
kill "$curl_pid" 2>/dev/null
wait "$curl_pid" 2>/dev/null || true # curl, killed, exits 143
for _ in $(seq 100); do
  logread "{\"after\":$cursor}"
  [ "$(jq '.open | length' <<<"$out")" = 0 ] && break
  sleep 0.05
done
got="$out"
expect "once its client goes, it is an entry and open no more" '[1,0]' "$(jq -c '[(.entries | length), (.open | length)]' <<<"$got")"
expect "  which keeps how far it got" '["/stream-open",1,2]' "$(jq -c '.entries[0] | [.path, .stream.written, .stream.chunks]' <<<"$got")"
end_session

# ────────────────────────────────────────────────────────────────────────────
step "a route's send: what liar sent and what came back are an entry of their own, marked sent"
cat >"$scratch/send.jsonnet" <<'EOF'
{
  '/jobs': {
    POST(req): {
      status: 202,
      body: { id: 'job-1' },
      send: [{ url: req.body.callbackUrl, headers: { 'X-Event': 'job.done' }, body: { id: 'job-1', state: 'done' } }],
    },
  },
  // The listener: this same mock, so the log holds the request as it arrived too.
  '/hooks': { POST(req): { status: 201, body: { thanks: req.body.id } } },
}
EOF
session send "$scratch/send.jsonnet" -q
curl -s -o /dev/null -H 'Content-Type: application/json' -d "{\"callbackUrl\": \"$base/hooks?n=1\"}" "$base/jobs"
for _ in $(seq 100); do
  logread
  [ "$(jq '[.entries[] | select(.sent)] | length' <<<"$out")" = 1 ] && break
  sleep 0.05
done
got="$out"
jobs="$(jq -c '[.entries[] | select(.path == "/jobs")][0]' <<<"$got")"
hooks="$(jq -c '[.entries[] | select(.path == "/hooks?n=1")][0]' <<<"$got")"
sent="$(jq -c '[.entries[] | select(.sent)][0]' <<<"$got")"
expect "the request is answered 202, and is not marked sent" '[202,null]' "$(jq -c '[.status, .sent]' <<<"$jobs")"
expect "the sent entry names the route and the seq it followed" "[\"POST /jobs\",$(jq '.seq' <<<"$jobs")]" "$(jq -c '[.sent.route, .sent.after]' <<<"$sent")"
expect "  and comes after it" true "$(jq --argjson j "$jobs" '.seq > $j.seq' <<<"$sent")"
expect "  its path is the whole URL it went to" "\"$base/hooks?n=1\"" "$(jq -c '.path' <<<"$sent")"
expect "  what it sent is what the listener received" \
  "$(jq -cS '[.method, .request.body, .request.headers["X-Event"], .request.headers["User-Agent"]]' <<<"$hooks")" \
  "$(jq -cS '[.method, .request.body, .request.headers["X-Event"], .request.headers["User-Agent"]]' <<<"$sent")"
expect "  what came back is what the listener answered" "$(jq -cS '[.status, .body]' <<<"$hooks")" "$(jq -cS '[.status, .body]' <<<"$sent")"
expect "  and nothing failed" null "$(jq -c '.sent.error' <<<"$sent")"

cursor="$(jq '.cursor' <<<"$got")"
curl -s -o /dev/null -H 'Content-Type: application/json' -d '{"callbackUrl": "http://192.0.2.1/hooks"}' "$base/jobs"
for _ in $(seq 100); do
  logread "{\"after\":$cursor}"
  [ "$(jq '[.entries[] | select(.sent)] | length' <<<"$out")" = 1 ] && break
  sleep 0.05
done
sent="$(jq -c '[.entries[] | select(.sent)][0]' <<<"$out")"
expect "a host beyond loopback is not sent to: status 0, and why" '[0,true]' \
  "$(jq -c '[.status, (.sent.error | contains("--send-to 192.0.2.1:80"))]' <<<"$sent")"
if grep -q 'POST /jobs did not send POST http://192.0.2.1/hooks: .*--send-to-any' "$log"; then
  ok "  and the warning is on stderr under -q, naming both flags"
else
  bad "  no warning on stderr for the refused send: $(cat "$log")"
fi
end_session

# ────────────────────────────────────────────────────────────────────────────
step "a send goes through the proxy HTTP_PROXY names, and the entry says which"
# The proxy: a second liar, which answers the absolute-form request a client sends a proxy by
# its path, as a forward proxy that reached hooks.test would. An https proxy (CONNECT) is the Go
# tests', since no tool here tunnels one.
cat >"$scratch/forward.jsonnet" <<'EOF'
{ '/{rest...}': { POST(req): { status: 200, body: { proxied: req.path.rest } } } }
EOF
"$LIAR" serve "$scratch/forward.jsonnet" --port 0 -q >"$scratch/forward.log" 2>&1 &
pids+=("$!")
proxy_port="$(wait_port "the forward proxy" "$!" "$scratch/forward.log")"
HTTP_PROXY="http://127.0.0.1:$proxy_port" NO_PROXY='' session send-proxy "$scratch/send.jsonnet" -q --send-to hooks.test
curl -s -o /dev/null -H 'Content-Type: application/json' -d '{"callbackUrl": "http://hooks.test/hooks"}' "$base/jobs"
for _ in $(seq 100); do
  logread
  [ "$(jq '[.entries[] | select(.sent)] | length' <<<"$out")" = 1 ] && break
  sleep 0.05
done
sent="$(jq -c '[.entries[] | select(.sent)][0]' <<<"$out")"
expect "the proxy answered it" '[200,"{\"proxied\":\"hooks\"}",null]' "$(jq -c '[.status, .body, .sent.error]' <<<"$sent")"
expect "  and the entry names the proxy as via" "\"127.0.0.1:$proxy_port\"" "$(jq -c '.sent.via' <<<"$sent")"
cursor="$(jq '.cursor' <<<"$out")"
curl -s -o /dev/null -H 'Content-Type: application/json' -d "{\"callbackUrl\": \"$base/hooks\"}" "$base/jobs"
for _ in $(seq 100); do
  logread "{\"after\":$cursor}"
  [ "$(jq '[.entries[] | select(.sent)] | length' <<<"$out")" = 1 ] && break
  sleep 0.05
done
sent="$(jq -c '[.entries[] | select(.sent)][0]' <<<"$out")"
expect "loopback goes direct, never through the proxy" '[201,null]' "$(jq -c '[.status, .sent.via]' <<<"$sent")"
end_session

# ────────────────────────────────────────────────────────────────────────────
step "store is GET and DELETE /_liar/store: the same data, read and reset, and each call is in the log"
cat >"$scratch/notes.jsonnet" <<'EOF'
local api = import 'liar/api.libsonnet';
local notes = api.stored('notes');
{
  store:: { notes: { '1': { id: 1, text: 'first' }, '10': { id: 10, text: 'tenth' } } },
  '/notes': api.list(notes) + api.create(notes),
}
EOF
session store "$scratch/notes.jsonnet" -q
expect "a create the mock answers mints 11" '{"id":11,"text":"new"}' \
  "$(curl -s -H 'Content-Type: application/json' -d '{"text":"new"}' "$base/notes")"
# storeread [arguments]: the store tool's data, compact, read off the text content, which is the
# answer as the mock ordered it; jq -c keeps that order.
storeread() {
  local args='{}'
  [ "$#" -eq 0 ] || args="$1"
  tool store "$args"
  jq -c '.result.content[0].text | fromjson | .data' <<<"$reply"
}
data="$(storeread)"
expect "the store tool holds it, records in key order, 10 after 1" \
  '{"notes":{"1":{"id":1,"text":"first"},"10":{"id":10,"text":"tenth"},"11":{"id":11,"text":"new"}}}' "$data"
expect "  which is what curl gets from GET /_liar/store, byte for byte" "$data" "$(curl -s "$base/_liar/store")"
initial='{"notes":{"1":{"id":1,"text":"first"},"10":{"id":10,"text":"tenth"}}}'
data="$(storeread '{"reset":true}')"
expect "reset puts the initial data back and answers it" "$initial" "$data"
expect "  which curl then gets too" "$data" "$(curl -s "$base/_liar/store")"
expect "  and the next create mints 11 again, the count reset with the data" '{"id":11,"text":"again"}' \
  "$(curl -s -H 'Content-Type: application/json' -d '{"text":"again"}' "$base/notes")"
expect "DELETE /_liar/store from curl is the same reset, and answers what the tool's did" "$initial" \
  "$(curl -s -X DELETE "$base/_liar/store")"
logread
expect "each read and reset is in the log, marked store, the tool's calls named as its own" \
  '["GET tool","GET curl","DELETE tool","GET curl","DELETE curl"]' \
  "$(jq -c '[.entries[] | select(.marker == "store") | "\(.method) \(if .request.headers["User-Agent"][0] == "liar mcp store tool" then "tool" else "curl" end)"]' <<<"$out")"
end_session

# ────────────────────────────────────────────────────────────────────────────
step "a router that does not load: routes is its error, verbatim, and the mock serves it"
"$LIAR" routes "$scratch/broken.jsonnet" >/dev/null 2>"$scratch/broken.cli" || true
session broken "$scratch/broken.jsonnet" -q
expect "routes is a tool error, as liar routes exits 3" true "$is_error"
expect "  and not valid" false "$(jq '.valid' <<<"$out")"
jq -r '.error' <<<"$out" >"$scratch/broken.mcp"
if cmp -s "$scratch/broken.cli" "$scratch/broken.mcp"; then ok "  its error is liar routes' own, byte for byte"; else bad "routes' error differs from liar routes': $(diff "$scratch/broken.cli" "$scratch/broken.mcp" | tr '\n' ' ')"; fi
expect "  and still names the base URL" true "$(jq '.baseURL | startswith("http://127.0.0.1:")' <<<"$out")"
curl -s -D "$scratch/broken.h" -o "$scratch/broken.body" "$base/x"
expect "the mock answers that same error as a 500" "500 config-error" \
  "$(tr -d '\r' <"$scratch/broken.h" | awk 'NR==1{c=$2} /^Liar:/{m=$2} END{print c" "m}')"
end_session

# ────────────────────────────────────────────────────────────────────────────
step "a router written with Express habits: routes warns as serve does, and still serves it"
"$LIAR" routes "$scratch/express.jsonnet" 2>&1 >/dev/null |
  sed -n 's/^liar: warning: //p' >"$scratch/warn.cli"
session express "$scratch/express.jsonnet" -q
jq -r '.warnings[]' <<<"$out" >"$scratch/warn.mcp"
if cmp -s "$scratch/warn.cli" "$scratch/warn.mcp"; then ok "the same $(wc -l <"$scratch/warn.cli") warnings, in the same order"; else bad "routes' warnings differ from liar routes': $(diff "$scratch/warn.cli" "$scratch/warn.mcp" | tr '\n' ' ')"; fi
sed -n 's/^liar: warning: //p' "$log" >"$scratch/warn.serving"
if cmp -s "$scratch/warn.cli" "$scratch/warn.serving"; then ok "  and the serving mock printed them on its stderr"; else bad "the serving mock's stderr warnings differ: $(diff "$scratch/warn.cli" "$scratch/warn.serving" | tr '\n' ' ')"; fi
if grep -q 'write "/u/{id}" instead' "$scratch/warn.cli"; then ok "  the path warning names what to write instead"; else bad "no warning naming /u/{id}"; fi
if grep -q PURGE "$scratch/warn.cli"; then
  bad "PURGE was warned about; a real API's extension method must stay silent"
else
  ok "  and an extension method, PURGE, is not warned about"
fi
expect "  routes is not a tool error: a warning never fails a load" false "$is_error"
expect "  and the warned route is served exactly as written" 405 "$(curl -s -o /dev/null -w '%{http_code}' "$base/u/:id")"
end_session

# ────────────────────────────────────────────────────────────────────────────
step "a native liar does not have: routes names it as liar check does, and the log carries the hint"
cat >"$scratch/natives.jsonnet" <<'EOF'
{ '/pick': { GET(req): { body: std.native('rand.pik')(1, ['a', 'b']) } } }
EOF
code=0
"$LIAR" check "$scratch/natives.jsonnet" >/dev/null 2>"$scratch/natives.err" || code=$?
sed -n 's/^liar: warning: //p' "$scratch/natives.err" >"$scratch/natives.cli"
expect "liar check exits 3 on it" 3 "$code"
session natives "$scratch/natives.jsonnet" -q
expect "the routes tool is not valid" false "$(jq '.valid' <<<"$out")"
jq -r '.warnings[]' <<<"$out" >"$scratch/natives.mcp"
if cmp -s "$scratch/natives.cli" "$scratch/natives.mcp"; then ok "  its warning is liar routes', byte for byte"; else bad "routes' warnings differ from liar routes': $(diff "$scratch/natives.cli" "$scratch/natives.mcp" | tr '\n' ' ')"; fi
if grep -qF "natives.jsonnet:1:32: std.native('rand.pik') is not one of liar's natives" "$scratch/natives.mcp" && grep -qF "nearest: rand.pick" "$scratch/natives.mcp"; then
  ok "  naming the file, line and column, the name, and the nearest native"
else
  bad "the warning does not name the native and its nearest: $(cat "$scratch/natives.mcp")"
fi
curl -s -o "$scratch/natives.body" "$base/pick"
logread
expect "  a request to it is a 500 whose log entry has the error alone as its body and the hint beside it" \
  "true true" "$(jq -r --rawfile b "$scratch/natives.body" '.entries[-1] | "\(.body == $b and (.body | startswith("RUNTIME ERROR"))) \(.hint | startswith("std.native(\u0027rand.pik\u0027)"))"' <<<"$out")"
end_session

step "a router that fails at a std member it does not have: routes carries liar routes' error and its hint"
cat >"$scratch/sortby.jsonnet" <<'EOF'
{ '/a': std.sortBy([2, 1], function(x) x) }
EOF
"$LIAR" routes "$scratch/sortby.jsonnet" >/dev/null 2>"$scratch/sortby.cli" || true
session sortby "$scratch/sortby.jsonnet" -q
{
  jq -r '.error' <<<"$out"
  jq -r '"liar: hint: " + .hint' <<<"$out"
} >"$scratch/sortby.mcp"
if cmp -s "$scratch/sortby.cli" "$scratch/sortby.mcp"; then ok "error and hint are liar routes' two, byte for byte"; else bad "routes' error and hint differ from liar routes': $(diff "$scratch/sortby.cli" "$scratch/sortby.mcp" | tr '\n' ' ')"; fi
if grep -qF "use api.sortBy" "$scratch/sortby.mcp"; then ok "  and the hint names api.sortBy"; else bad "the hint does not name api.sortBy: $(cat "$scratch/sortby.mcp")"; fi
end_session

step "no liar file yet: the instructions say what serve prints, a request is logged, and a router written then is served"
root="$PWD"
mkdir "$scratch/norouter"
printf '%s\n' 'openapi: 3.0.3' 'info: { title: pets, version: "1" }' 'paths: {}' >"$scratch/norouter/openapi.yaml"
cd "$scratch/norouter"
"$LIAR" serve --port 0 -q >"$scratch/norouter.serve" 2>&1 &
serve_pid=$!
pids+=("$serve_pid")
wait_port "serve with no router" "$serve_pid" "$scratch/norouter.serve" >/dev/null || bad "serve with no router did not start"
kill "$serve_pid"
wait "$serve_pid" 2>/dev/null || true
session norouter "$scratch/norouter/liar.jsonnet" reload -q
cd "$root"
state="$(sed -n 's/^liar: \(no liar\.jsonnet yet: .*\)$/\1/p' "$scratch/norouter.serve")"
hint="$(sed -n 's/^liar: hint: \(openapi\.yaml here .*\)$/\1/p' "$scratch/norouter.serve")"
if [ -n "$state" ] && [ -n "$hint" ]; then ok "serve says the router is missing, and names the liar import command for the spec"; else bad "serve did not say so: $(cat "$scratch/norouter.serve")"; fi
preface="$(jq -r '.result.instructions' <<<"$init" | head -n 1)"
if grep -qF -- "No ${state#no }." <<<"$preface" && grep -qF -- "$hint." <<<"$preface"; then ok "  and the instructions say the same, in the same words"; else bad "the instructions do not say what serve does: $preface"; fi
expect "a request before any route is answered 500" 500 "$(curl -s -o /dev/null -w '%{http_code}' "$base/orders?search=status==shipped")"
logread
expect "  and logged as it arrived" '"/orders?search=status==shipped"' "$(jq -c '[.entries[].path] | last' <<<"$out")"
printf '%s\n' "{ '/orders': { GET: { body: [] } } }" >"$scratch/norouter/liar.jsonnet"
code=""
for _ in $(seq 1 40); do
  code="$(curl -s -o /dev/null -w '%{http_code}' "$base/orders")"
  [ "$code" = 200 ] && break
  sleep 0.05
done
expect "a router written afterwards is served, with no restart" 200 "$code"
end_session

step "a router's onError:: shapes liar's own 404, and the log says why when it fails"
cat >"$scratch/onerror.jsonnet" <<'EOF'
{
  onError:: function(e)
    if e.path == '/fails' then error 'no shape here' else { body: { code: e.marker, message: e.message } },
  '/ok': { GET: { body: { ok: true } } },
}
EOF
session onerror "$scratch/onerror.jsonnet" -q
expect "the routes tool is valid: a good function loads with no warning" true "$(jq '.valid' <<<"$out")"
expect "a 404 is in the router's shape, and still liar's" \
  '404 not-found {"code":"not-found","message":"no route matches GET /nope"}' \
  "$(curl -s -D "$scratch/onerror.head" -o "$scratch/onerror.body" -w '%{http_code}' "$base/nope") $(sed -n 's/^Liar: \([a-z-]*\).*/\1/ip' "$scratch/onerror.head") $(cat "$scratch/onerror.body")"
curl -s -o /dev/null "$base/fails"
logread
expect "  the log has both, marked, and the shaped one has no onError" \
  'not-found - not-found' \
  "$(jq -r '[.entries[-2].marker, (.entries[-2].onError // "-"), .entries[-1].marker] | join(" ")' <<<"$out")"
expect "  the one whose function raised has liar's own body, and says why, Jsonnet's error verbatim" \
  'true true' \
  "$(jq -r '.entries[-1] | "\(.body | startswith("{\"detail\":\"no route matches GET /fails\"")) \(.onError | startswith("RUNTIME ERROR: no shape here"))"' <<<"$out")"
end_session

# ────────────────────────────────────────────────────────────────────────────
step "records with a misspelt field: routes reports what liar check does, until they are fixed"
mkdir "$scratch/pet"
(cd "$scratch/pet" && "$LIAR" import "$OLDPWD/testdata/openapi/petstore3/openapi.yaml" >/dev/null)
echo '[{ "id": 10, "name": "doggie", "photoUrls": [], "staus": "sold" }]' >"$scratch/pet/data/Pet.json"
code=0
"$LIAR" check "$scratch/pet/liar.jsonnet" >/dev/null 2>"$scratch/check.cli" || code=$?
expect "liar check exits 3" 3 "$code"
session check "$scratch/pet/liar.jsonnet" reload -q
expect "the routes tool is not valid" false "$(jq '.valid' <<<"$out")"
jq -r '.warnings[] | "liar: warning: " + .' <<<"$out" >"$scratch/check.mcp"
if cmp -s "$scratch/check.cli" "$scratch/check.mcp"; then ok "  its warnings are liar check's, byte for byte"; else bad "routes' warnings differ from liar check's: $(diff "$scratch/check.cli" "$scratch/check.mcp" | tr '\n' ' ')"; fi
if grep -q '^liar: warning: data/Pet.json\[0\].staus: not a field of Pet$' "$scratch/check.cli"; then ok "  naming the file, the record and the field"; else bad "no warning names data/Pet.json[0].staus"; fi
# A later mtime and a new size, so the reload watcher sees the edit.
sleep 0.05
echo '[{ "id": 10, "name": "doggie", "photoUrls": [], "status": "sold" }]' >"$scratch/pet/data/Pet.json"
tool routes '{}'
expect "once the record is fixed, routes is valid with no warnings" 'true []' "$(jq -r '"\(.valid) \(.warnings | tostring)"' <<<"$out")"
end_session

# ────────────────────────────────────────────────────────────────────────────
step "under -v the block goes to stderr and stdout stays the protocol"
session verbose "$scratch/liar.jsonnet" -v
curl -s -o /dev/null -H 'X-Probe: 1' "$base/ok"
logread
expect "the request is in the log" '"1"' "$(jq -c '.entries[0].request.headers["X-Probe"][0]' <<<"$out")"
if grep -q '^< X-Probe: 1$' "$log"; then ok "and in -v's block on stderr"; else bad "-v's block for the request is not on stderr"; fi
curl -s -o /dev/null "$base/trace-long"
logread '{"after":1}'
expect "a trace past 64 KiB is cut there in the log, marked, with its true size" '[65536,true,true]' \
  "$(jq -c '.entries[0] | [(.trace | length), .traceTruncated, (.traceBytes > 70000)]' <<<"$out")"
expect "  and -v printed all of it" "$(jq '.entries[0].traceBytes' <<<"$out")" \
  "$(sed -n 's/^\* trace: //p' "$log" | grep -F 'tttt' | wc -c)"
big="$(head -c 20000 /dev/zero | tr '\0' 'h')"
curl -s -o /dev/null -H "X-Big: $big" "$base/ok?q=$big"
logread
expect "a header past 4 KiB and a target past 8 KiB are cut in the log, and marked" '[4096,true,8192,true]' \
  "$(jq -c '.entries[2] | [(.request.headers["X-Big"][0] | length), .request.headersTruncated, (.path | length), .pathTruncated]' <<<"$out")"
expect "  while the request before it carries neither mark" '[null,null]' \
  "$(jq -c '.entries[0] | [.request.headersTruncated, .pathTruncated]' <<<"$out")"
expect "  and -v printed the whole header" 20000 "$(sed -n 's/^< X-Big: //p' "$log" | head -1 | tr -d '\n' | wc -c)"
end_session
expect "not one line on stdout, in any session, was anything but JSON-RPC" 0 "$stray"

# ────────────────────────────────────────────────────────────────────────────
step "under --tls the base URL is https, and a proxied request is in the log, marked"
"$LIAR" serve "$scratch/liar.jsonnet" -q --no-reload --port 0 >"$scratch/upstream.log" 2>&1 &
pids+=("$!")
upport=""
for _ in $(seq 1 100); do
  upport="$(sed -n 's/.*listening on 127\.0\.0\.1:\([0-9]*\)$/\1/p' "$scratch/upstream.log")"
  [ -n "$upport" ] && break
  sleep 0.05
done
[ -n "$upport" ] || {
  echo "tap: the upstream never reported a port"
  cat "$scratch/upstream.log"
  exit 1
}
cat >"$scratch/proxy.jsonnet" <<'EOF'
{ '/ok': { GET: { proxy: std.extVar('up') } } }
EOF
session tls "$scratch/proxy.jsonnet" -q --tls --var "up=http://127.0.0.1:$upport"
expect "the routes tool reports an https base URL" true "$(jq '.baseURL | startswith("https://127.0.0.1:")' <<<"$out")"
if grep -q "listening on $base\$" "$log"; then ok "  the one stderr announces"; else bad "stderr does not announce $base"; fi
expect "  and curl -k reaches the upstream through it" 200 "$(curl -sk -o /dev/null -w '%{http_code}' "$base/ok")"
tool log '{}'
expect "the proxied request is in the log" '"/ok"' "$(jq -c '.entries[-1].path' <<<"$out")"
expect "  with the upstream's status" 200 "$(jq -c '.entries[-1].status' <<<"$out")"
expect "  marked proxied" '"proxied"' "$(jq -c '.entries[-1].marker' <<<"$out")"
end_session

# ────────────────────────────────────────────────────────────────────────────
step "LIAR_ variables set serve's and mcp's flags, and a name liar does not read leaves stdout the protocol"
cat >"$scratch/clock.jsonnet" <<'EOF'
local time = import 'liar/time.libsonnet';
{ '/now': { GET(req): { body: { now: time.now() } } } }
EOF
LIAR_CLOCK=2001-02-03T04:05:06Z LIAR_PORT=0 LIAR_NO_RELOAD=1 \
  "$LIAR" serve "$scratch/clock.jsonnet" >"$scratch/env-serve.log" 2>&1 &
pids+=("$!")
envport=""
for _ in $(seq 1 100); do
  envport="$(sed -n 's/.*listening on 127\.0\.0\.1:\([0-9]*\)$/\1/p' "$scratch/env-serve.log")"
  [ -n "$envport" ] && break
  sleep 0.05
done
[ -n "$envport" ] || {
  echo "tap: serve under LIAR_PORT=0 never reported a port"
  cat "$scratch/env-serve.log"
  exit 1
}
ok "serve under LIAR_PORT=0 listens on a free port"
expect "  and answers at LIAR_CLOCK's instant" '"2001-02-03T04:05:06Z"' \
  "$(curl -s "http://127.0.0.1:$envport/now" | jq -c .now)"
export LIAR_CLOCK=2002-03-04T05:06:07Z LIAR_POTR=9
session env "$scratch/clock.jsonnet"
unset LIAR_CLOCK LIAR_POTR
expect "mcp answers at LIAR_CLOCK's instant" '"2002-03-04T05:06:07Z"' "$(curl -s "$base/now" | jq -c .now)"
if grep -q '^liar: warning: LIAR_POTR is not a variable liar reads; nearest: LIAR_PORT$' "$log"; then
  ok "  the unknown LIAR_POTR is a warning on stderr"
else
  bad "stderr has no warning for LIAR_POTR: $(cat "$log")"
fi
tool log '{}'
expect "  and the session goes on: the request is in the log" '"/now"' "$(jq -c '.entries[-1].path' <<<"$out")"
end_session
expect "  and not one line on stdout was anything but JSON-RPC" 0 "$stray"

# ────────────────────────────────────────────────────────────────────────────
step "--strict: a config error ends the session with a nonzero exit"
session strict "$scratch/liar.jsonnet" -q --strict
start="$(date +%s%N)"
expect "the config error is served" 500 "$(curl -s -o /dev/null -w '%{http_code}' "$base/bug")"
gone=0
for _ in $(seq 1 60); do
  kill -0 "$mcp_pid" 2>/dev/null || {
    gone=1
    break
  }
  sleep 0.05
done
elapsed=$((($(date +%s%N) - start) / 1000000))
if [ "$gone" = 1 ]; then ok "the process exited ${elapsed} ms after it, with the session still open"; else bad "still running ${elapsed} ms after a --strict config error"; fi
end_session
expect "  with status 3, the input's fault" 3 "$status"
if grep -q 'a config error was served under --strict' "$log"; then ok "  saying why, on stderr"; else bad "stderr does not say why it exited"; fi

# ────────────────────────────────────────────────────────────────────────────
step "no stray process"
for p in "${pids[@]}"; do kill "$p" 2>/dev/null || true; done
for p in "${pids[@]}"; do wait "$p" 2>/dev/null || true; done
alive=0
for p in "${pids[@]}"; do kill -0 "$p" 2>/dev/null && alive=1; done
if [ "$alive" = 0 ]; then ok "every liar mcp this script started has exited"; else bad "a process was left running"; fi

finish
