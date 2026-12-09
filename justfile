# just, not make: no target here builds a file make could compare timestamps on,
# and a recipe takes arguments (just test ./cmd/liar). go-task through `go tool`
# would need no install, but adds about twenty modules to go.mod.
# versions.env is the one place a tool version is pinned, and
# scripts/install-tool.sh checks every download against it.
set shell := ["bash", "-euo", "pipefail", "-c"]
set dotenv-filename := "versions.env"
set dotenv-load

binary := "liar"

# Every shell script the repository runs
shell_files := "systest/*.sh scripts/*.sh .githooks/pre-commit"

# List the recipes
[private]
default:
    @{{ just_executable() }} --list --justfile {{ justfile() }}

# Static binary: no cgo in the tree, so the host's C compiler cannot change it
[group('dev')]
build:
    CGO_ENABLED=0 go build -o {{ binary }} ./cmd/liar

# Build, then run liar with the given arguments
[group('dev')]
run *args='serve': build
    ./{{ binary }} {{ args }}

# Rewrite every Go and Jsonnet file in place (check runs fmt-check instead)
[group('dev')]
fmt:
    scripts/fmt.sh

# Run the benchmarks, of every package or the ones given; a measurement, never a gate, so neither check nor CI runs it
[group('dev')]
bench *args='./...':
    go test -run '^$' -bench . -benchmem {{ args }}

# Remove the binary and what a build left in dist/
[group('dev')]
clean:
    rm -f {{ binary }}
    rm -rf dist

# The commit gate the pre-commit hook runs: needs Go, and bash, grep and git for the guard
[group('check')]
check: fmt-check vet test guard

# Fail on a file that cites a decision ID, or names what is not public; systest/public-text.sh says what it reads
[group('check')]
guard:
    ./systest/public-text.sh

# Fail on any unformatted Go or Jsonnet file; writes nothing, so the hook leaves no fix unstaged
[group('check')]
fmt-check:
    scripts/fmt.sh --check

# go vet over every package
[group('check')]
vet:
    go vet ./...

# Go tests; the packages default to ./...
[group('check')]
test *args='./...':
    go test {{ args }}

# Tests under -race, the only real test of the VM pool's safety, in a shuffled order, so a test that leans on another's leftovers fails here; too slow for the hook
[group('check')]
race:
    CGO_ENABLED=1 go test -race -shuffle=on ./...

# golangci-lint, shellcheck and shfmt over the shell scripts, markdownlint-cli2 over the Markdown, then actionlint and zizmor over the workflows; stricter than vet, not in check, but run it before calling anything done
[group('check')]
lint:
    golangci-lint run
    shellcheck -x {{ shell_files }}
    shfmt -i 2 -ci -d {{ shell_files }}
    markdownlint-cli2
    actionlint
    # zizmor refuses an empty GH_TOKEN, which the devcontainer exports when the host has none; unset, it runs offline and says so
    [ -n "${GH_TOKEN:-}" ] || unset GH_TOKEN; zizmor --no-progress .github

# Query the vulnerability database; needs the network, so CI runs it rather than the hook
[group('check')]
vuln:
    govulncheck ./...

# The systest scripts' own checks, examples over HTTP (Hurl), liar mcp over stdio, then the links of the front page and the community files, the marked blocks and links of the skill, the plugin and the docs, the docs' page list and the landing page's demos
[group('system')]
systest:
    go install ./cmd/liar
    ./systest/selftest.sh
    ./systest/run.sh
    ./systest/tap.sh
    ./systest/docs.sh
    ./systest/docs.sh skill/SKILL.md skill/reference/router.md skill/reference/builtins.md skill/reference/import.md skill/README.md
    ./systest/docs.sh plugin/README.md plugin/skills/*/SKILL.md
    ./systest/docs.sh $(find docs -name '*.md' | sort)
    ./systest/llms-txt.sh
    ./systest/site.sh

# liar import over 35 pinned public OpenAPI specs: recognition rate, CRUD walks, never worse than stateless; fetches, so neither check nor systest
[group('system')]
corpus:
    ./systest/corpus.sh

# What the privacy page of the docs promises of the binary: the linked packages that could reach the network against systest/privacy-deps.txt, then every command under strace; Linux with strace, so not in systest
[group('system')]
privacy:
    go install ./cmd/liar
    ./systest/privacy.sh

# The liar plugin as Claude Code installs it, and its container templates built and served on liar's image, built from its Dockerfile; needs claude and docker, so not in systest
[group('system')]
plugin:
    ./systest/plugin.sh

# Build the docs, docs/, with mdBook into dist/docs and check the rendered HTML, whose ids and links can differ from GitHub's
[group('system')]
docs: mdbook-version
    mdbook build docs
    ./systest/docs-built.sh dist/docs

# The host is IPv4 loopback, not mdbook's default "localhost": that resolves to ::1 in a container, which a forwarded port cannot reach. mdbook rejects a repeated --hostname, so it cannot be overridden through args; 0.0.0.0 would expose the server to the network.

# Serve the docs on http://localhost:3000 and rebuild them on changes; arguments go to mdbook serve (--port, --open)
[group('dev')]
docs-serve *args: mdbook-version
    mdbook serve docs --hostname 127.0.0.1 {{ args }}

# What Pages serves, in dist/pages: the landing page (site/) at the root and the docs under docs/, then checked; MDBOOK_OUTPUT__HTML__SITE_URL is the docs' path on the host (pages.yml sets it)
[group('system')]
site:
    MDBOOK_OUTPUT__HTML__SITE_URL="${MDBOOK_OUTPUT__HTML__SITE_URL:-/docs/}" {{ just_executable() }} --justfile {{ justfile() }} docs
    rm -rf dist/pages
    mkdir -p dist/pages
    cp -R site/. dist/pages/
    cp -R dist/docs dist/pages/docs
    # Pages answers a missing path with the 404.html at the site's root; the docs' one finds its assets through site-url.
    cp dist/docs/404.html dist/pages/404.html
    ./systest/pages.sh dist/pages

# What Pages serves for a release, in dist/pages: the landing page, the docs of the tag under docs/ and this checkout's under docs/dev/, then checked; with no tag, this checkout's docs at both (pages.yml runs it)
[group('system')]
pages tag='':
    JUST={{ just_executable() }} ./scripts/build-pages.sh {{ tag }}

# Build what Pages serves and serve it on http://localhost:8000; arguments go to python3 -m http.server (a port, --bind)
[group('dev')]
site-serve *args='8000': site
    python3 -m http.server --directory dist/pages {{ args }}

# The licences of every module the binary links, for each system a release is built for, into THIRD_PARTY_LICENSES/ (a release's archives and image carry it); fetches go-licenses
[group('release')]
licenses:
    ./scripts/licenses.sh save THIRD_PARTY_LICENSES

# A release built locally into dist/, with nothing pushed or published: the six archives, checksums, SBOMs and the image for both platforms; needs goreleaser, syft and docker
[group('release')]
release-snapshot:
    goreleaser release --snapshot --clean

[private]
mdbook-version:
    @[[ "$(mdbook --version 2>/dev/null)" == "mdbook v$MDBOOK_VERSION" ]] || { echo "docs: need mdbook v$MDBOOK_VERSION on PATH (scripts/install-tool.sh mdbook <dir>)" >&2; exit 127; }

# Use .githooks/, whose pre-commit runs `just check`; once per clone
[group('setup')]
hooks:
    git config core.hooksPath .githooks

# Every tool's installed version against versions.env; fails only if go or just is missing or too old
[group('setup')]
doctor:
    scripts/doctor.sh

# Rewrite versions.env to each tool's latest release that is a week old, with its hashes; every tool, or the ones given. The tools workflow runs it weekly
[group('setup')]
bump-tools *args:
    scripts/bump-tools.sh {{ args }}
