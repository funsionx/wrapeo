FROM --platform=$BUILDPLATFORM golang:1.27.1-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY packages/runner ./packages/runner
COPY internal ./internal
ARG TARGETOS
ARG TARGETARCH
RUN GOOS=$TARGETOS GOARCH=$TARGETARCH CGO_ENABLED=0 go build -trimpath -o /wrapeo-runner ./packages/runner

FROM --platform=$BUILDPLATFORM alpine:3.23 AS gvisor
ARG TARGETARCH
WORKDIR /gvisor
RUN apk add --no-cache ca-certificates curl bzip2 \
    && case "$TARGETARCH" in \
        amd64) arch=x86_64; checksum=8f8f9763dc3dc7df0962ad1cd694d06542154f9b56bfc5d385d94efb698a55e5bef9835841840f173725c3a8f029c33d786f6902225dbd05edeb5984fa2c2a55 ;; \
        arm64) arch=aarch64; checksum=a4b84d18a5908a9aecf9fc4267d0832d8232a7cb199bd0b29a71c7f08aace9935a2fc98f543b29ac1479524a59a2837ba5e1716d2cf81cf1d0714cb83d07c617 ;; \
        *) exit 1 ;; \
    esac \
    && curl --fail --silent --show-error --location --retry 3 "https://storage.googleapis.com/gvisor/releases/release/20261130.0/$arch/gvisor.tar.bz2" -o gvisor.tar.bz2 \
    && printf '%s  gvisor.tar.bz2\n' "$checksum" | sha512sum -c - \
    && tar -xjf gvisor.tar.bz2

FROM node:26.14.0-bookworm-slim AS node

FROM debian:bookworm-slim
COPY --from=node / /opt/wrapeo/node-root/
RUN mkdir -p /opt/wrapeo/node-root/package /opt/wrapeo/node-root/work
COPY --from=gvisor /gvisor/runsc /usr/local/bin/runsc
COPY --from=gvisor /gvisor/gvisor-bin /usr/local/bin/gvisor-bin
COPY --from=build /wrapeo-runner /wrapeo-runner
USER 65532:65532
EXPOSE 8081
ENTRYPOINT ["/wrapeo-runner"]
