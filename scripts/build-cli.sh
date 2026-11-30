#!/usr/bin/env bash
set -euo pipefail

output=${1:?provide an output directory}
revision=${2:?provide the revision being packaged}
mkdir -p "$output"
staging="$(mktemp -d)"
trap 'rm -rf "$staging"' EXIT
for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64; do
    target_os=${target%/*}
    target_arch=${target#*/}
    GOOS="$target_os" GOARCH="$target_arch" CGO_ENABLED=0 \
        go build -trimpath -o "$staging/wrapeo" ./packages/cli
    COPYFILE_DISABLE=1 tar -czf "$output/wrapeo-$revision-$target_os-$target_arch.tar.gz" -C "$staging" wrapeo
done
