# The release image, ghcr.io/ph-s/liar. GoReleaser builds it from the binaries it built
# (.goreleaser.yaml, dockers_v2), which it puts in the build context under $TARGETPLATFORM/.
# Nothing is compiled here, so it builds for every platform without emulation.
#
# distroless static: no shell and no package manager, the CA bundle and tzdata a static Go
# binary may read, and a nonroot user. Pinned by digest; Dependabot proposes the next one.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5

ARG TARGETPLATFORM
COPY $TARGETPLATFORM/liar /usr/bin/liar
# Apache-2.0 §4(d) asks every redistribution to carry NOTICE; the binary links the modules
# whose licences are in THIRD_PARTY_LICENSES.
COPY LICENSE NOTICE TRADEMARK.md /usr/share/doc/liar/
COPY THIRD_PARTY_LICENSES /usr/share/doc/liar/THIRD_PARTY_LICENSES

# liar listens on loopback by default, which a published port (-p) cannot reach in a
# container. The binary's default does not change; LIAR_HOST is the image's.
ENV LIAR_HOST=0.0.0.0

# No WORKDIR: a mock lives at the root of its own repository, and the user says where it is
# (docker run -w, a compose service's working_dir:, or a mock image's own WORKDIR). No
# HEALTHCHECK: distroless has no client to run one, and an orchestrator checks a port itself.
ENTRYPOINT ["liar"]
CMD ["serve"]
