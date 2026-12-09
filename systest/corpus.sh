#!/usr/bin/env bash
# The corpus check: `liar import` over real public OpenAPI specs, which shows "any spec" rather
# than claiming it. It is not part of `just check` or `just systest`, since it fetches; run it
# with `just corpus`.
#
# The specs are pinned: each is a file of the APIs.guru openapi-directory at one commit,
# fetched from GitHub by that commit and held to the sha256 below, and cached outside the
# repository ($CORPUS_CACHE, by default ~/.cache/liar-corpus/<commit>). None is vendored.
# They were chosen for their styles (REST, JSON:API, HAL, Stripe-, GitHub- and DRF-like), by the
# markers internal/openapi/corpus_test.go's specStyle reads, and their CRUD-looking path
# families, before liar import was run on any of them.
#
# For each spec the check (TestCorpus) imports it stateful and stateless, runs what
# `liar check` runs, walks every stateful resource through create, read, list,
# update, read, delete and a read that is a 404 with request bodies drawn from the schemas,
# holds every response to the spec, and sends every operation the same requests against both
# imports. It reports the recognition rate: CRUD-looking path families (an item path ending in
# a parameter, with a GET, below a collection with a POST or an item with a PUT, PATCH or
# DELETE; schemas are not read) against those liar made stateful, per spec and overall, with
# every miss and the reason the analysis gave. A spec that fails to import is reported, not
# left out. The check fails when an operation answers worse stateful than stateless; an answer
# that breaks the spec only where a data/ record the spec's own example seeded already does,
# which `liar check` reports at import, is counted apart, as "seeded". It takes about
# 12 minutes here, most of it the GitHub specs, whose mock reloads in seconds. Then it imports
# each spec with the binary and writes the coverage line liar import ends with, and the time the
# import took, beside the report.
#
# The licence each spec states in info.license, or "none stated"; each spec remains its
# owner's, under the owner's terms, and the APIs.guru collection is published under CC0:
#   github.com/api.github.com.2022-11-28/1.1.4   MIT
#   github.com/ghes-2.18/1.1.4                   MIT
#   stripe.com/2022-11-15                        none stated
#   asana.com/1.0                                Apache 2.0
#   notion.com/1.0.0                             none stated
#   netbox.dev/3.4                               Apache v2 License
#   netboxdemo.com/2.8                           Apache v2 License
#   motaword.com/1.0                             none stated
#   docker.com/hub/beta                          none stated
#   rebilly.com/2.1                              Rebilly
#   tvmaze.com/1.0                               none stated
#   configcat.com/v1                             none stated
#   nexmo.com/conversation/2.0.1                 none stated
#   osf.io/2.0                                   Apache 2.0
#   art19.com/1.0.0                              none stated
#   vimeo.com/3.4                                none stated
#   telnyx.com/2.0.0                             MIT
#   bitbucket.org/2.0                            none stated
#   digitalocean.com/2.0                         Apache 2.0
#   box.com/2.0.0                                Apache-2.0
#   apple.com/app-store-connect/1.4.1            none stated
#   files.com/0.0.1                              none stated
#   xero.com/xero_accounting/2.9.4               none stated
#   trello.com/1.0                               Trello : Terms of Service
#   squareup.com/2.0                             Apache 2.0
#   keycloak.local/1                             none stated
#   clever-cloud.com/1.0.0                       none stated
#   influxdata.com/2.0.0                         none stated
#   increase.com/0.0.1                           none stated
#   vercel.com/0.0.1                             none stated
#   hetzner.cloud/1.0.0                          none stated
#   rumble.run/2.15.0                            Commercial
#   reverb.com/3.0                               Apache 2.0
#   appwrite.io/server/0.9.3                     BSD-3-Clause
#   getpostman.com/1.20.0                        none stated
#
#   ./systest/corpus.sh
#   CORPUS_REPORT=corpus.txt ./systest/corpus.sh
set -euo pipefail

cd "$(dirname "$0")/.."
prog=corpus
# shellcheck source=systest/lib.sh
. systest/lib.sh

need curl sha256sum go

commit=f04b8d0bcd39c52e1cf3ad7a5fe744709832ae49
# style|path below APIs/ at $commit|sha256
specs=(
  'GitHub-like|github.com/api.github.com.2022-11-28/1.1.4/openapi.yaml|7f60738d5fcf361a4ebf7135249681c7cd9574df3add10683ff16c7d1bcae45c'
  'GitHub-like|github.com/ghes-2.18/1.1.4/openapi.yaml|e45f78af6c22c3a798e76fea7d5e43331a6debd03082c5009591e34fd6981874'
  'Stripe-like|stripe.com/2022-11-15/openapi.yaml|fba83fd7ff9ce87eafa0fbbc15c382b176dac204ca21b72df1a8c361441d9ecf'
  'Stripe-like|asana.com/1.0/openapi.yaml|4ce2c6eafa40cc6e3d40c1b2534cb95fd0d8511902a7cdb00a8c4847b239510d'
  'Stripe-like|notion.com/1.0.0/openapi.yaml|9bc037c3d9d66ae4c85e1996319cf67a38867dbbd23bed4f5d8a633cca32c226'
  'DRF-like|netbox.dev/3.4/openapi.yaml|730d1a4411490466a0faa83895bf81679318857f444108e10471905aaf38275d'
  'DRF-like|netboxdemo.com/2.8/openapi.yaml|c77be765d49bebf90623a940d124dd846eadc06c67d1871f801a5979d552a53f'
  'DRF-like|motaword.com/1.0/openapi.yaml|a24150d9ddaed9b9070861deee24e1fb82f5d1c113cdb8bc7f4e387f0b444016'
  'DRF-like|docker.com/hub/beta/openapi.yaml|1f3c7460f74d8567bb7b10057aa3804c5b88ee380b065a9bd14d726b348eccc6'
  'HAL|rebilly.com/2.1/openapi.yaml|c26e9458d8af126719e412ccee6101ab07ffe22f10f4f9cb1128bd34ca1340fe'
  'HAL|tvmaze.com/1.0/openapi.yaml|d74e37b951a03b17ccd271777c0083053992f91b9c58e8681a51ca88af4eab62'
  'HAL|configcat.com/v1/openapi.yaml|b9966a13821c28bfa7663eb53e04b7994fc1cb82e46e3dba22e72f2886238dfe'
  'HAL|nexmo.com/conversation/2.0.1/openapi.yaml|6eb10fee318269b7131a3a0d43897e8d33774a31db3cec86b3d33ffc05eb05b4'
  'JSON:API|osf.io/2.0/openapi.yaml|cdcf786527cbc25296204b370846686f3e76083f12c7a50e419b19aa53b03e5b'
  'JSON:API|art19.com/1.0.0/openapi.yaml|61626739dfcc9df876396c55852dbd8d900b004024c8dd42c3fe373140c823db'
  'REST|vimeo.com/3.4/openapi.yaml|3c3376025d9f36348ba64a2c50c4326fe864a72880451b2eccf2eab986cf9c58'
  'REST|telnyx.com/2.0.0/openapi.yaml|32bcade2361d93161327af6c12bf0ac615668e652eb0a9b12cf6b20fcaa8689c'
  'REST|bitbucket.org/2.0/openapi.yaml|1765d8a44451249986f9aeaa99d9dda8134cd68e447af4d68460826daff47a85'
  'REST|digitalocean.com/2.0/openapi.yaml|5bd3a4800c4396372cb80d99cc82b49463e4a3f136b63d1794c19f13da37cf63'
  'REST|box.com/2.0.0/openapi.yaml|8fdc22ddf19d734dd3372a5545324ac43eae55e169651e22bb31b85f0623bc9e'
  'REST|apple.com/app-store-connect/1.4.1/openapi.yaml|f9c4ecdde77a1d270740ebc7a4dff8df670fd6fdcb8b4a719d462de0eeb8adff'
  'REST|files.com/0.0.1/openapi.yaml|1b44c0b79d1d8ad6f6d3d271c3fd25b35aff0ad91117f71c7f238435dc9be542'
  'REST|xero.com/xero_accounting/2.9.4/openapi.yaml|f83a65a9203292053d87add06c80a27ac56cc0f6e2b275e44178ee687b263558'
  'REST|trello.com/1.0/openapi.yaml|d563070894491a9c2da6563cda530d3dd9ad11627ef477aed1dbe6d29997047e'
  'REST|squareup.com/2.0/openapi.yaml|3e820f5ce38aae3ea91999433f5b4798512e0170128bc4bea85dfccab492db01'
  'REST|keycloak.local/1/openapi.yaml|0a9eeb3620f3719f2b8d26bfb71736e2341d9a92ec2b83c80a9bbd031fd24322'
  'REST|clever-cloud.com/1.0.0/openapi.yaml|d8d069462b3b933a721efcf10b506d1f1326df3f09fe9c2781f4248cfb519159'
  'REST|influxdata.com/2.0.0/openapi.yaml|0faafaaf7ec6fe809f1b6d40a3050881d5503e5046c765f61ff9d20174e9f27c'
  'REST|increase.com/0.0.1/openapi.yaml|fb0f7c943a616959f87dd6cb4901b4416b045981c2ecb3d358fb72c0e7d0f7c3'
  'REST|vercel.com/0.0.1/openapi.yaml|65e9c34eefc5925ec44f6a375912deabcd7354f9e15d1af94533cf98b7bb2b48'
  'REST|hetzner.cloud/1.0.0/openapi.yaml|70bf0dbbe366f68bb3ccd53b3e3927e708131e4a075386bb5627c7296f7ae0f7'
  'REST|rumble.run/2.15.0/openapi.yaml|f19592f8c97ec102f267f76c3c5a9d9025c1de8ee78b157165cc7243a94be2de'
  'REST|reverb.com/3.0/openapi.yaml|8b1a6ea18de65a458bb544631a5228c66f9fce58ad3e576886ccda3c0ef51676'
  'REST|appwrite.io/server/0.9.3/openapi.yaml|075a036a7e2c7de757268dee16a2370468f86b0982c21646e38b0a727412f610'
  'REST|getpostman.com/1.20.0/openapi.yaml|6efaf82339f2dc8035ed077ca361b9fc56eb1bd30c44b355409736c521bbe1af'
)

cache="${CORPUS_CACHE:-$HOME/.cache/liar-corpus/$commit}"
mkdir -p "$cache"
for entry in "${specs[@]}"; do
  IFS='|' read -r _ path sum <<<"$entry"
  file="$cache/$(tr '/' '_' <<<"$path")"
  if [ ! -f "$file" ] || [ "$(sha256sum "$file" | cut -d' ' -f1)" != "$sum" ]; then
    curl -fsS --retry 3 --max-time 300 -o "$file.part" \
      "https://raw.githubusercontent.com/APIs-guru/openapi-directory/$commit/APIs/$path" ||
      die "fetching $path failed"
    got="$(sha256sum "$file.part" | cut -d' ' -f1)"
    [ "$got" = "$sum" ] || die "$path: sha256 $got, want $sum"
    mv "$file.part" "$file"
  fi
done

report="${CORPUS_REPORT:-$cache/report.txt}"
echo "$prog: ${#specs[@]} specs in $cache; the report goes to $report" >&2
CORPUS_DIR="$cache" CORPUS_REPORT="$report" go test ./internal/openapi -run '^TestCorpus$' -count=1 -timeout 3h -v

# Coverage after a fresh import, as liar import prints it, and how long the import took: the
# count an agent's work starts from. TestCorpus cannot count it, since internal/coverage
# imports internal/openapi, so it is the binary's own line, spec by spec.
bin="$(mktemp -d)"
trap 'rm -rf "$bin"' EXIT
go build -o "$bin/liar" ./cmd/liar
coverage="${report%.txt}-coverage.txt"
: >"$coverage"
for entry in "${specs[@]}"; do
  IFS='|' read -r _ path _ <<<"$entry"
  file="$cache/$(tr '/' '_' <<<"$path")"
  mock="$(mktemp -d)"
  start=$SECONDS
  line="$(cd "$mock" && "$bin/liar" import "$file" 2>&1 >/dev/null | grep '^liar import: coverage:' || echo "liar import: no count; the import failed")"
  printf '%-60s %4ds  %s\n' "$path" "$((SECONDS - start))" "${line#liar import: }" | tee -a "$coverage" >&2
  rm -rf "$mock"
done
echo "$prog: the coverage after each import is in $coverage" >&2
