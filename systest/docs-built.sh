#!/usr/bin/env bash
# System tests for the mdBook build of docs/. docs.sh holds the markdown
# sources true against the binary; this holds the built HTML true against mdBook's own
# rendering of those same sources: a page can pass docs.sh and still break once mdBook
# rewrites its links, so this reads the actual output, never the markdown.
#
# Three things a markdown link check cannot see:
#
#   - mdBook's own heading-id algorithm may not agree with GitHub's, so an #anchor docs.sh
#     accepted can still 404 in the docs.
#   - the docs link liar's code by its URL on GitHub, under REPO_URL/blob/main/ or
#     /tree/main/, and a relative link that leaves the docs reaches a file that is not
#     published: only the docs' own build output is published, beside the landing page, and the
#     rest of the repository is not on the site. Such a link fails. With DOCS_REF set (docs built for a
#     release of liar), each link to the code is rewritten, in the built HTML only, from
#     main to that ref, so the docs show the code they describe. Every link to the code must
#     name a file, or a folder for /tree/, in the checkout of liar's code.
#   - a `<!-- liar:... -->` marker is an HTML comment already; mdBook could in principle
#     escape it into visible text instead of passing it through as a real comment.
#
# A link to README.md, the introduction, is written as README.html, a redirect page that
# book.toml asks mdBook for. The page has no ids of its own, so a link's #anchor is checked on
# the page the redirect names.
#
#   ./systest/docs-built.sh                         # dist/docs, the justfile's own build-dir
#   ./systest/docs-built.sh path/to/built/docs
#   DOCS_REF=<tag or sha> ./systest/docs-built.sh
set -euo pipefail

cd "$(dirname "$0")/.."
prog=docs-built
# shellcheck source=systest/lib.sh
. systest/lib.sh
REPO_ROOT="$PWD"
OUT="${1:-dist/docs}"
REPO_URL=https://github.com/ph-s/liar
DOCS_REF="${DOCS_REF:-main}"

need awk sed grep find realpath
[ -d "$OUT" ] || die "$OUT not found; run 'just docs' first"
OUT_ABS="$(realpath -m -- "$OUT")"

abspath() { realpath -m -- "$1"; }

# follow_redirect <abs html file>: the file itself, or, for an mdBook redirect page, the page its
# meta refresh names, a few hops at most.
follow_redirect() {
  local f="$1" to
  for _ in 1 2 3; do
    to="$(sed -nE 's/.*http-equiv="refresh" content="0; URL=([^"#]*)[^"]*".*/\1/p' "$f" 2>/dev/null | head -n 1)"
    [ -n "$to" ] || break
    f="$(abspath "$(dirname "$f")/$to")"
  done
  printf '%s\n' "$f"
}
relpath() { # relpath <abs path under $REPO_ROOT>
  local p="$1"
  case "$p" in
    "$REPO_ROOT"/*) printf '%s\n' "${p#"$REPO_ROOT"/}" ;;
    "$REPO_ROOT") printf '.\n' ;;
    *) printf '%s\n' "$p" ;;
  esac
}

# from_site_root <file> <href>: an href that starts at the host's root, as the <base> mdBook writes
# into 404.html from site-url, made relative to <file>'s folder. site-url is where the docs sit on
# the host, so it is the built docs' root here. Any other href is printed as it is.
SITE_URL="${MDBOOK_OUTPUT__HTML__SITE_URL:-/}"
from_site_root() {
  local file="$1" href="$2" rest path anchor=""
  case "$href" in
    "$SITE_URL"*) rest="${href#"$SITE_URL"}" ;;
    *)
      printf '%s\n' "$href"
      return 0
      ;;
  esac
  path="${rest%%#*}"
  case "$rest" in *'#'*) anchor="#${rest#*#}" ;; esac
  printf '%s%s\n' "$(realpath -m --relative-to="$(dirname "$file")" -- "$OUT_ABS/$path")" "$anchor"
}

# classify_href <file> <href>: sets CLASS to one of
#   same-page   internal   outofdocs   external   broken
# and, for outofdocs, REPO_REL (path relative to $REPO_ROOT).
classify_href() {
  local file="$1" href="$2" outdir path anchor resolved rel_outdir base1 base2 base path_md c abs
  case "$href" in
    http://* | https://* | mailto:* | tel:* | javascript:* | data:*)
      CLASS=external
      return 0
      ;;
  esac
  path="${href%%#*}"
  if [ -z "$path" ]; then
    CLASS=same-page
    return 0
  fi
  outdir="$(dirname "$file")"
  resolved="$(abspath "$outdir/$path")"
  if [ "$resolved" = "$OUT_ABS" ] || [[ "$resolved" == "$OUT_ABS"/* ]]; then
    CLASS=internal
    return 0
  fi
  # Escapes the docs. Two bases are tried: the directory mdBook mirrors 1:1 from docs/'s
  # own layout (the ordinary case), and docs/'s own root (mdBook renormalizes a link's
  # depth when it copies content into print.html, generated at the docs' root).
  rel_outdir="${outdir#"$OUT_ABS"}"
  rel_outdir="${rel_outdir#/}"
  if [ -n "$rel_outdir" ]; then base1="docs/$rel_outdir"; else base1="docs"; fi
  base2="docs"
  for base in "$base1" "$base2"; do
    for path_md in "$path" "${path%.html}.md"; do
      # mdBook rewrites a relative link ending in .md to .html even when the target
      # isn't one of its own chapters (e.g. ../README.md); try the .md form too.
      [ "$path_md" = "$path" ] && [[ "$path" == *.html ]] && continue
      c="$base/$path_md"
      abs="$(abspath "$REPO_ROOT/$c")"
      if [ -e "$abs" ]; then
        CLASS=outofdocs
        REPO_REL="$(relpath "$abs")"
        return 0
      fi
    done
  done
  CLASS=broken
  return 0
}

# ────────────────────────────────────────────────────────────────────────────
# Rewrite: the links to the code, from main to the ref the docs are built for.

if [ "$DOCS_REF" != main ]; then
  step "rewriting the links to $REPO_URL from main to $DOCS_REF"
  rewritten=0
  while IFS= read -r file; do
    n="$({ grep -oE "(href|src)=\"$REPO_URL/(blob|tree)/main/" "$file" || true; } | wc -l)"
    [ "$n" = 0 ] && continue
    sed -i -E "s#((href|src)=\"$REPO_URL/(blob|tree))/main/#\\1/$DOCS_REF/#g" "$file"
    rewritten=$((rewritten + n))
  done < <(find "$OUT_ABS" -name '*.html' | sort)
  ok "$rewritten link(s) to the code rewritten"
fi

# ────────────────────────────────────────────────────────────────────────────
# Check: every link and anchor, over the (possibly just-rewritten) built HTML.

step "every link and #anchor in the built docs resolves"
files=()
while IFS= read -r f; do files+=("$f"); done < <(find "$OUT_ABS" -name '*.html' | sort)
[ "${#files[@]}" -gt 0 ] || { bad "no .html files found under $OUT"; }

internal_checked=0
rewritten_checked=0
links_bad=0

for file in "${files[@]}"; do
  while IFS=$'\t' read -r line href; do
    [ -n "$href" ] || continue
    case "$href" in /*) href="$(from_site_root "$file" "$href")" ;; esac
    classify_href "$file" "$href"
    case "$CLASS" in
      same-page)
        anchor="${href#*#}"
        [ -n "$anchor" ] || continue
        ids "$file" | grep -qxF -- "$anchor" || {
          bad "$(relpath "$file"):$line: #$anchor not found on this page"
          links_bad=$((links_bad + 1))
        }
        ;;
      internal)
        internal_checked=$((internal_checked + 1))
        path="${href%%#*}"
        anchor=""
        case "$href" in *'#'*) anchor="${href#*#}" ;; esac
        target="$(abspath "$(dirname "$file")/$path")"
        if [ ! -e "$target" ]; then
          bad "$(relpath "$file"):$line: link to $href: $(relpath "$target") does not exist in the docs"
          links_bad=$((links_bad + 1))
          continue
        fi
        if [ -n "$anchor" ]; then
          target="$(follow_redirect "$target")"
          if [[ "$target" != *.html ]] || ! ids "$target" | grep -qxF -- "$anchor"; then
            bad "$(relpath "$file"):$line: link to $href: $(relpath "$target") has no #$anchor"
            links_bad=$((links_bad + 1))
          fi
        fi
        ;;
      outofdocs)
        bad "$(relpath "$file"):$line: $href leaves the docs for $REPO_REL, which is not published; link the code under $REPO_URL/blob/main/"
        links_bad=$((links_bad + 1))
        ;;
      broken)
        bad "$(relpath "$file"):$line: link to $href does not resolve, in the docs or the repository"
        links_bad=$((links_bad + 1))
        ;;
      external)
        if [[ "$href" == "$REPO_URL"/blob/* || "$href" == "$REPO_URL"/tree/* ]]; then
          rewritten_checked=$((rewritten_checked + 1))
          rest="${href#"$REPO_URL"/}"
          kind="${rest%%/*}"
          rest="${rest#*/}"
          ref="${rest%%/*}"
          reporel="${rest#*/}"
          reporel="${reporel%%#*}"
          reporel="${reporel%/}"
          if [ "$ref" != "$DOCS_REF" ]; then
            bad "$(relpath "$file"):$line: $href: ref is $ref, not $DOCS_REF"
            links_bad=$((links_bad + 1))
          elif [ ! -e "$reporel" ]; then
            bad "$(relpath "$file"):$line: $href: $reporel does not exist in the repository"
            links_bad=$((links_bad + 1))
          elif [ -d "$reporel" ] && [ "$kind" != tree ]; then
            bad "$(relpath "$file"):$line: $href: $reporel is a directory, wanted tree not blob"
            links_bad=$((links_bad + 1))
          elif [ ! -d "$reporel" ] && [ "$kind" != blob ]; then
            bad "$(relpath "$file"):$line: $href: $reporel is a file, wanted blob not tree"
            links_bad=$((links_bad + 1))
          fi
        fi
        ;;
    esac
  done < <(hrefs "$file")
done
[ "$links_bad" = 0 ] && ok "$internal_checked in-docs and $rewritten_checked code link(s) checked across ${#files[@]} pages"

# ────────────────────────────────────────────────────────────────────────────
# The liar: markers are HTML comments in the markdown; they must still be exactly that,
# not escaped into visible text, in what mdBook renders.

step "liar: markers stayed HTML comments; a marked block still rendered as code"
marker_bad=0
for file in "${files[@]}"; do
  while IFS=: read -r line text; do
    case "$text" in
      *'<!--'*'liar:'*'-->'*) ;;
      *)
        bad "$(relpath "$file"):$line: a liar: marker is visible, not inside an HTML comment: $text"
        marker_bad=$((marker_bad + 1))
        ;;
    esac
  done < <(grep -noE '.*liar:(root|write|run|serve|stop)[^<]*' "$file" || true)
done
pre_count="$(cat "${files[@]}" | grep -c '<pre><code' || true)"
[ "$pre_count" -gt 0 ] || {
  bad "no <pre><code> block found anywhere in the docs; marked fences did not render"
  marker_bad=$((marker_bad + 1))
}
[ "$marker_bad" = 0 ] && ok "markers stayed comments, $pre_count code block(s) rendered"

# ────────────────────────────────────────────────────────────────────────────
# The privacy page says the docs load nothing from another site, so a reader's visit reaches
# only GitHub Pages. A link a reader clicks may leave; a script, stylesheet, font, image or frame
# fetched on load may not. A Rust block counts too: mdBook's script asks play.rust-lang.org about
# every element of class playground as the page opens.

step "the built docs load nothing from another site"
fetch_bad=0
loaded=("${files[@]}")
while IFS= read -r f; do loaded+=("$f"); done < <(find "$OUT_ABS" -name '*.css' | sort)
for file in "${loaded[@]}"; do
  while IFS=: read -r line what; do
    bad "$(relpath "$file"):$line: fetched from another site on load: $what"
    fetch_bad=$((fetch_bad + 1))
  done < <(grep -noE 'src="(https?:)?//[^"]*"|<link[^>]*href="(https?:)?//[^"]*"|url\(["'\'']?(https?:)?//[^)]*\)|@import[^;]*(https?:)?//[^;]*|class="[^"]*playground[^"]*"' "$file" || true)
done
[ "$fetch_bad" = 0 ] && ok "nothing fetched from another site"

# ──────────────────────────────────────────────────────────────────────────────
# The banner on every page is drawn by the theme's script, so its link is in no page's HTML and
# the link check above never reads it. A fixture built without the theme has no banner to check.

step "the page the experimental banner links to is built"
banner_bad=0
banner_links=0
while IFS= read -r script; do
  while IFS= read -r target; do
    banner_links=$((banner_links + 1))
    [ -e "$OUT_ABS/$target" ] || {
      bad "$(relpath "$script"): the banner links to $target, which the docs do not have"
      banner_bad=$((banner_bad + 1))
    }
  done < <(grep -oE "reference/[a-z-]+\.html" "$script" || true)
done < <(find "$OUT_ABS/theme" -name 'liar*.js' 2>/dev/null | sort)
[ "$banner_bad" = 0 ] && ok "$banner_links banner link(s) resolve"

finish
