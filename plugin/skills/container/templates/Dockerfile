# An image of the mock in this folder. The base image holds liar, which serves the
# liar.jsonnet in its working directory on port 8080, to every address the container
# has. The image names no folder of its own: this one is named for the mock.
ARG BASE_IMAGE=ghcr.io/ph-s/liar:latest
FROM ${BASE_IMAGE}
WORKDIR /payments-mock
COPY . .
