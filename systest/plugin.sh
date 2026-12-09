#!/usr/bin/env bash
# Holds the liar plugin in plugin/ to what the docs' page says of it: that Claude Code
# installs it with the two lines the page and the landing page show, and that the container skill's
# templates serve a mock from liar's image as written. plugin/plugin_test.go holds the files'
# formats and the page's copies of the templates; this runs them. Codex is not run here: the test
# holds its manifests to the format Codex documents, and nothing installs them.
#
# The templates are built on liar's image as a release builds it: the Dockerfile at the root,
# around a static liar built from this tree, in the build context GoReleaser lays out (the binary
# under $TARGETPLATFORM/, the licence files beside it). The Dockerfile's BASE_IMAGE argument
# chooses the base, so the template is built unchanged, and the published image is not needed.
#
# It needs claude and docker, so it is `just plugin`'s, not `just systest`'s. Docker may run on
# another host, as it does from a devcontainer. A port published there is not this machine's
# loopback, so a request goes to the published port first and then to the container's address.
# A path here is not that host's either, so the scratch tree is under dist/, which a devcontainer
# mounts from the host, and a bind mount names the path the host gives it.
#
#   ./systest/plugin.sh
set -euo pipefail

cd "$(dirname "$0")/.."
prog=plugin
# shellcheck source=systest/lib.sh
. systest/lib.sh

need go claude docker curl jq timeout
docker compose version >/dev/null 2>&1 || die "docker compose not found"
repo="$PWD"
templates=plugin/skills/container/templates
base="liar-plugin-systest-$$-base"
# The image of the mock, under the name and tags the container skill proposes: the spec's version,
# that version and a commit, and latest. compose.yaml loads the first, as the app's repository does.
image=registry.example.com/payments-mock
tags=("$image:2.3.0" "$image:2.3.0-0000000" "$image:latest")

mkdir -p dist
dir="$(mktemp -d "$repo/dist/plugin-systest.XXXXXX")"
containers=()
project=""
cleanup() {
  [ "${#containers[@]}" -eq 0 ] || docker rm -f "${containers[@]}" >/dev/null 2>&1 || true
  [ -z "$project" ] || (cd "$dir/app" && docker compose -p "$project" down -v >/dev/null 2>&1) || true
  docker image rm -f "${tags[@]}" "$base" >/dev/null 2>&1 || true
  rm -rf "$dir"
}
trap cleanup EXIT

# fetch <container> <path>: the body the mock in <container> answers GET <path> with. It tries
# the port published on 127.0.0.1, then port 8080 at each address the container has, for up to
# five seconds, since the server binds after the container starts.
fetch() {
  local cid="$1" path="$2" hostport addrs addr _
  hostport="$(docker port "$cid" 8080/tcp 2>/dev/null | sed -n 's/^127\.0\.0\.1:\([0-9]*\)$/\1/p' | head -n 1)"
  addrs="$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}} {{end}}' "$cid")"
  for _ in $(seq 1 50); do
    if [ -n "$hostport" ] && curl -fsS -m 2 "http://127.0.0.1:$hostport$path" 2>/dev/null; then
      return 0
    fi
    for addr in $addrs; do
      curl -fsS -m 2 "http://$addr:8080$path" 2>/dev/null && return 0
    done
    sleep 0.1
  done
  echo "$prog: no answer to GET $path from container $cid; its log:" >&2
  docker logs "$cid" >&2 || true
  return 1
}

# host_path <path>: <path> as the Docker daemon names it. When this script runs in a container
# the daemon knows, such as a devcontainer, it is the source of the mount <path> is under, with the
# rest of <path> after it; anywhere else it is <path>.
host_path() {
  local path="$1" mounts
  if ! mounts="$(docker inspect -f '{{range .Mounts}}{{.Destination}}{{"\t"}}{{.Source}}{{println}}{{end}}' "$(hostname)" 2>/dev/null)"; then
    echo "$path"
    return
  fi
  awk -F '\t' -v path="$path" '
    $1 != "" && (path == $1 || index(path, $1 "/") == 1) && length($1) > length(best) { best = $1; src = $2 }
    END { if (best == "") print path; else print src substr(path, length(best) + 1) }
  ' <<<"$mounts"
}

want='{"email":"bob@example.com","id":2,"name":"Bob Baker"}'

step "Claude Code reads the marketplace and the plugin"
for p in . plugin; do
  if out="$(claude plugin validate "$p" 2>&1)"; then
    ok "claude plugin validate $p"
  else
    bad "claude plugin validate $p failed:"$'\n'"$out"
  fi
done

step "the two install lines install the plugin, with every skill"
# A config folder of its own, so the user's own plugins and settings are neither read nor changed.
# The marketplace is this tree, as /plugin marketplace add ph-s/liar is the same tree on GitHub.
export CLAUDE_CONFIG_DIR="$dir/claude"
mkdir -p "$CLAUDE_CONFIG_DIR"
if timeout 60 claude plugin marketplace add "$repo" >"$dir/add.log" 2>&1 &&
  timeout 60 claude plugin install liar@liar >"$dir/install.log" 2>&1; then
  ok "claude plugin marketplace add, then claude plugin install liar@liar"
else
  bad "the plugin did not install:"$'\n'"$(cat "$dir/add.log" "$dir/install.log" 2>/dev/null)"
fi
skills="$(find plugin/skills -mindepth 1 -maxdepth 1 -type d | wc -l)"
if timeout 30 claude plugin details liar@liar 2>&1 | grep -q "Skills ($skills)"; then
  ok "the installed plugin has all $skills skills"
else
  bad "claude plugin details liar@liar does not list $skills skills:"$'\n'"$(timeout 30 claude plugin details liar@liar 2>&1)"
fi
unset CLAUDE_CONFIG_DIR

step "liar's image, built from its Dockerfile"
# For the platform of the host Docker runs on, which need not be this machine's. The licences of
# what the binary links are left empty: fetching them is the release's step, not this test's.
arch="$(docker version -f '{{.Server.Arch}}')"
ctx="$dir/base"
mkdir -p "$ctx/linux/$arch" "$ctx/THIRD_PARTY_LICENSES"
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -o "$ctx/linux/$arch/liar" ./cmd/liar
cp Dockerfile LICENSE NOTICE TRADEMARK.md "$ctx/"
docker build -q --platform "linux/$arch" -t "$base" "$ctx" >/dev/null
ok "built $base"

# The two repositories the container skill writes into. The mock's, payments-mock: the mock at its
# root, the Dockerfile and .dockerignore beside it, and folders the image must leave out. The app's,
# app: the compose file at its root.
mock="$dir/payments-mock"
mkdir -p "$mock" "$dir/app"
cp -R examples/minimal/. "$mock/"
cp "$templates/Dockerfile" "$mock/Dockerfile"
cp "$templates/dockerignore" "$mock/.dockerignore"
cp "$templates/compose.yaml" "$dir/app/compose.yaml"
# Valid Jsonnet, so liar eval in the image succeeds exactly when the file is there.
left_out=(update/old .git)
for left in "${left_out[@]}"; do
  mkdir -p "$mock/$left"
  echo "'not part of the mock'" >"$mock/$left/marker.jsonnet"
done

step "the Dockerfile template builds an image of the mock, under the three proposed tags"
args=()
for t in "${tags[@]}"; do args+=(-t "$t"); done
docker build -q --build-arg "BASE_IMAGE=$base" "${args[@]}" "$mock" >/dev/null
ok "built ${tags[*]}"
cid="$(docker run -d -p 127.0.0.1::8080 "${tags[0]}")"
containers+=("$cid")
if got="$(fetch "$cid" /users/2)" && [ "$got" = "$want" ]; then
  ok "GET /users/2 answers Bob"
else
  bad "GET /users/2 answered '${got:-}', want '$want'"
fi
# The image's working directory is the mock, so a command run in it reads the copied folder.
if docker run --rm "${tags[0]}" routes 2>/dev/null | grep -q '/users/{id}'; then
  ok "liar routes in the image lists the mock's routes"
else
  bad "liar routes in the image does not list /users/{id}"
fi
for left in "${left_out[@]}"; do
  if docker run --rm "${tags[0]}" eval "$left/marker.jsonnet" >/dev/null 2>&1; then
    bad ".dockerignore did not leave $left out of the image"
  else
    ok ".dockerignore leaves $left out of the image"
  fi
done

step "the compose template in the app's repository loads the image and serves the mock"
project="liar-plugin-systest-$$"
# The template publishes the host's 8080, which another server may hold; the override publishes a
# free port on loopback instead, and puts the service on the default bridge, where the container's
# own address is reachable from a devcontainer too. Everything else is the template's. The image is
# the one just built, so compose pulls nothing.
printf '%s\n' 'services:' '  payments:' '    ports: !override' '      - "127.0.0.1::8080"' \
  '    network_mode: bridge' >"$dir/app/override.yaml"
compose=(docker compose -p "$project" -f compose.yaml -f override.yaml)
if (cd "$dir/app" && "${compose[@]}" up -d --pull never >"$dir/compose.log" 2>&1); then
  cid="$(cd "$dir/app" && "${compose[@]}" ps -q payments)"
  if got="$(fetch "$cid" /users/2)" && [ "$got" = "$want" ]; then
    ok "GET /users/2 answers Bob"
  else
    bad "GET /users/2 answered '${got:-}', want '$want'"
  fi
  if [ "$(docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' "$cid" | grep -c '^LIAR_STRICT=1$')" = 1 ]; then
    ok "the service sets LIAR_STRICT=1"
  else
    bad "the service does not set LIAR_STRICT=1"
  fi
else
  bad "docker compose did not start the service:"$'\n'"$(cat "$dir/compose.log")"
fi

step "liar's image serves a checkout of the mock as it is, mounted at its own path"
# The image names no folder, so the mount is at the path the host gives the checkout, and the
# command runs there: the container skill's way to run one command in the image.
hp="$(host_path "$mock")"
cid="$(docker run -d -v "$hp:$hp:ro" -w "$hp" -p 127.0.0.1::8080 "$base")"
containers+=("$cid")
if got="$(fetch "$cid" /users/2)" && [ "$got" = "$want" ]; then
  ok "GET /users/2 answers Bob"
else
  bad "GET /users/2 answered '${got:-}', want '$want'"
fi

finish
