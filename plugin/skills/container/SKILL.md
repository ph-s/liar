---
name: container
description: Prepares a liar mock to run in a container in place of the real API. In the mock's repository, it writes an image of the mock, tagged with the version of its OpenAPI spec. In an app's repository, it writes a compose service that loads that image. Use when the user wants the mock in Docker or docker compose, wants to publish an image of the mock, or wants a drop-in replacement for a backend in a stack of services.
---

# Serve a mock from a container

The image `ghcr.io/ph-s/liar` holds liar. It serves the `liar.jsonnet` in its working directory on
port `8080`, to every address the container has. It names no folder of its own. An image of a mock
is liar's image with the mock's folder copied into a folder named for the mock, which is its
working directory.

This skill follows one pattern: one repository for each mock, and one image of it for each
version of its spec. An app's tests load the image at the version of the spec the app is written
against, in place of the real backend. So the work is in two places:

- Part A, in the mock's repository, writes the image.
- Part B, in the app's repository, writes the compose service that loads the image.

The templates are beside this file:

- [templates/Dockerfile](templates/Dockerfile): an image of the mock, built from its folder
- [templates/dockerignore](templates/dockerignore): what the image leaves out
- [templates/compose.yaml](templates/compose.yaml): a service that loads the image

To serve the mock from the binary on this machine instead, use the `liar:local` skill.

## 1. Find out where you are

1. If the current folder or the repository root holds a `liar.jsonnet`, do part A.
2. Otherwise, do part B.
3. If the user asks for both, do part A in the mock's repository first.

## Part A: the image of the mock

### A1. Before you start

1. Make sure the folder holds everything the mock reads. A file outside the folder is not in the
   image.
2. If `liar` is installed, run `liar check`. If it exits 3, tell the user what it printed and stop.

### A2. Write the Dockerfile

1. Copy `templates/Dockerfile` to `<folder>/Dockerfile`.
2. Copy `templates/dockerignore` to `<folder>/.dockerignore`.
3. Replace `payments-mock` in `WORKDIR` with the name of the mock's repository. If the user names
   another folder, use that one.
4. If `liar` is installed, run `liar version`.
5. If its first word is a release, such as `v0.3.1`, replace `latest` in the Dockerfile with it.

The version of liar that the mock was written against then serves it. If a file is already there,
do not replace it. Show the user the difference.

### A3. Choose the name and the tags

1. Ask the user for the image's name, such as `ghcr.io/<owner>/<repository>`. Offer the
   repository's own name on its host.
2. Read `info.version` in the spec in `spec/`. It is `<version>`.
3. Run `git rev-parse --short HEAD`. It is `<sha>`.

Propose three tags to the user:

- `<version>`, the image for that version of the spec. A fix to the mock pushes it again.
- `<version>-<sha>`, one build that never changes.
- `latest`, the newest version of the spec.

The user's pipeline builds and pushes the tags. Do not write a pipeline.

### A4. Build it

Do this step only if `docker version` prints a server version.

1. Run this, with the name and the tags from step A3:

   ```sh
   docker build -t <name>:<version> -t <name>:<version>-<sha> -t <name>:latest <folder>
   ```

2. Run `docker run --rm -d -p 127.0.0.1:8080:8080 <name>:<version>`. It prints the container's
   ID.
3. Run `curl -s http://127.0.0.1:8080<path>` for one route that `liar routes` lists.
4. Run `docker stop <ID>`.

Do not push the image. A push publishes the mock, and that is the user's choice.

### A5. Add the image to the README

1. In the "Run it" section of `README.md`, add the line that serves the image:
   `docker run --rm -p 8080:8080 <name>:<version>`.
2. Tell the user the tags, and the two commands their pipeline runs on each change: the build in
   step A4, then `docker push --all-tags <name>`.

## Part B: the service in the app's repository

### B1. Choose the image

1. If the user names the mock's repository, read its `README.md`. It names the image.
2. Otherwise, ask the user for the image's name.
3. Ask the user for the version of the spec that the app is written against. Use it as the tag.

### B2. Write the service

1. Read the `compose.yaml` at the repository root, if there is one.
2. Add the service from `templates/compose.yaml`. Keep every other service as it is.
3. Name the service for the API it stands in for. Replace `payments` with that name, everywhere.
4. Replace `registry.example.com/payments-mock:2.3.0` with the image and its tag.
5. If port `8080` on the host is taken, change the first `8080` in `ports`.

For a dev loop on a checkout of the mock, use the commented `image`, `volumes` and `working_dir`
lines in place of the image. Mount the checkout at the folder the mock's Dockerfile names in
`WORKDIR`. liar then reloads the mock on every save.

### B3. Make it a drop-in replacement

The code under test keeps its configuration except for the address of the API.

- If the code reads the address from a setting, set it to `http://<service>:8080` inside compose.
  From the host, it is `http://127.0.0.1:8080`.
- If the code calls the API by its real host name, add that name to `aliases` in the service.
  The mock must also answer with a certificate the code trusts. Tell the user that
  `LIAR_TLS_CA` and `LIAR_TLS_CA_KEY` name a certificate authority the code trusts, from which liar
  signs a certificate for any name.
- A setting of liar is a `LIAR_` variable in `environment`. `LIAR_STRICT` ends the server on a
  router's error. `LIAR_VAR_<name>` sets the variable `<name>` that the mock reads.

Do not put a certificate authority's key in an image or a repository. Whoever holds it can sign a
certificate for any site. Mount it as a secret.

### B4. Try it

Do this step only if `docker version` prints a server version.

1. Run `docker compose up -d <service>`.
2. Run `curl -s http://127.0.0.1:8080<path>` for one route the mock has.
3. If the mock's README names where it serves its spec, run its command that shows the version.
   It must print the version that the image's tag names.
4. If it does not answer, run `docker compose logs <service>`. Tell the user what it printed.
5. Run `docker compose down` when the user is done.

## One command in the image

To run one liar command in liar's image without a service, mount the mock's folder at its own path,
and run the command there:

```sh
docker run --rm -v "$PWD:$PWD" -w "$PWD" ghcr.io/ph-s/liar routes
```

An error then names the same paths as on this machine.

## Report

Tell the user the files you wrote, the image's name and tags or the service's name and address,
and how to start it.
