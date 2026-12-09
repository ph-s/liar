---
name: update
description: Takes a new version of an OpenAPI spec into a liar mock imported from the old one, keeps the user's edits, and adds the new version to the changelog in the mock's README. Use when the API a mock stands in for published a new spec, or when the user asks to update, refresh or re-import a liar mock.
---

# Take in a new version of the spec

liar does not merge a new version into an edited mock. The same spec always imports to the same
files. So the difference between an import of the old version and one of the new version is only
what the spec changed. GNU `patch` applies that difference to the user's files.

The new version is the file or the URL that the user named. If they named none, read the source
in the mock's `README.md`. If it is a URL, ask the user whether to fetch the new version from it.
Otherwise, ask the user for the file or the URL.

## 1. Before you start

1. Run `liar version`.
2. If `liar` is not found, use the `liar:install` skill. Then start this skill again.
3. Find the mock's folder. It holds the `liar.jsonnet` whose header names the spec, usually as
   `spec/<name>`. If the repository holds more than one, ask the user which.
4. Run `git status` on the folder. If it has changes, ask the user to commit them first.
   The commit is how the user undoes the update.

## 2. See what the new version adds

`<new>` is the file or the URL of the new version. Run
`liar test --coverage --spec <new> <folder>/liar.jsonnet`. Show the user what it lists.

If the folder is in git and the user made few edits, offer the short way. If the user takes it, do
these steps in the mock's folder. Otherwise, go to section 3.

1. Copy or download the new version over the spec that the header names, usually `spec/<name>`.
2. If the old spec had `x-liar-` keys, add them to this copy. `git show HEAD:./spec/<name>`
   prints the old spec.
3. Run `liar import spec/<name> . --overwrite`. Use the flags of the first import, such as
   `--stateless`.
4. Bring the user's edits back from the git diff.
5. Read each line that says a file was `left as it was`. Some of these files are the user's own.
   The new version dropped the others.
6. Move the edits that the mock still needs out of each dropped file. Ask the user before you
   delete it.
7. Go to section 4, "Test the result".

## 3. Keep the edits with patch

1. Run `liar docs import`. Read its section "Take in a new version of the spec".
2. Do what that section says, in the mock's folder. You may also stop its last loop when the user
   accepts each part that is still open.

If the mock serves its spec where the real API does, that route reads the file in `spec/`. It then
serves the new version, with no change to the route.

## 4. Test the result

1. Run `liar check`.
2. Run `liar test`.
3. Run `liar test --coverage`. It lists what the new version left open.

## 5. Add the version to the README

1. In `README.md`, set the spec's version to the new `info.version`. If the source changed, set
   it too.
2. Add an entry to the top of the changelog, headed with the new version.
3. In the entry, write what the spec changed, each conflict and how you resolved it, and each
   file the new version dropped.
4. If there is no `README.md`, write one from the import skill's template,
   [../import/templates/README.md](../import/templates/README.md).

## 6. Report

Tell the user the changelog entry and what `liar test --coverage` reports as open.

Do not commit. The user reads the diff and commits it. To publish an image of the new version,
use the `liar:container` skill.
