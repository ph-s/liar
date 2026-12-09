---
name: install
description: Installs the liar binary, or finds that it is not needed because Docker can run liar's image. Use when a liar skill finds no liar on PATH, or when the user asks to install liar.
---

# Install liar

liar is one binary. This plugin holds no copy of it, so this skill installs it with what the
machine already has. It uses only the ways the docs' install section names:
<https://liar.ph-s.ch/docs/#install>.

Do not install anything before the user agrees to the command. The command changes their machine.

## 1. Find out what is there

1. Run `liar version`.
2. If it prints a version, tell the user the version and stop. Nothing is missing.
3. Run `go version`.
4. Run `docker version`.

## 2. Install with Go

Do this step if `go version` printed a version.

1. Show the user this command, and ask whether to run it:

   ```sh
   go install github.com/ph-s/liar/cmd/liar@latest
   ```

2. If the user agrees, run it.
3. Run `go env GOPATH`. The binary is in its `bin` folder.
4. If that folder is not on `PATH`, tell the user the line to add to their shell's profile:
   `export PATH="$PATH:$(go env GOPATH)/bin"`.
5. Run `liar version`. If it prints a version, liar is installed.

The Go module proxy serves the source, and Go checks it against its checksum database.

## 3. Use the container image instead

Do this step if Go is not there and `docker version` printed a server version.

Install nothing. Tell the user these three things:

- The `liar:container` skill needs only Docker. It serves the mock from the image
  `ghcr.io/ph-s/liar`.
- Any other liar command runs in the image, with the current folder mounted at its own path:
  `docker run --rm -v "$PWD:$PWD" -w "$PWD" ghcr.io/ph-s/liar check`.
- The other skills of this plugin call `liar` directly. To use them, install Go and run this skill
  again, or put a release binary on `PATH`.

## 4. Neither is there

Tell the user to download a binary for their system from the releases page,
<https://github.com/ph-s/liar/releases>, and to put `liar` on their `PATH`. Then stop.
