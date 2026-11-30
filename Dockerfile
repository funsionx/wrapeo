FROM --platform=$BUILDPLATFORM golang:1.27.1-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/wrapeo-core ./cmd/wrapeo-core
COPY internal ./internal
ARG TARGETOS
ARG TARGETARCH
RUN GOOS=$TARGETOS GOARCH=$TARGETARCH CGO_ENABLED=0 go build -trimpath -o /wrapeo-core ./cmd/wrapeo-core

FROM scratch
ARG WRAPEO_REVISION=unknown
LABEL org.opencontainers.image.revision=$WRAPEO_REVISION
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /wrapeo-core /wrapeo-core
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/wrapeo-core"]
