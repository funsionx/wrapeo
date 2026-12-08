#!/usr/bin/env bash
# Verify the release Runner image with the same sandbox restrictions as Compose.
set -euo pipefail

image=${WRAPEO_RUNNER_IMAGE:?provide the built Runner image}
temp_dir=$(mktemp -d)
trap 'rm -rf "$temp_dir"' EXIT
GOOS=linux CGO_ENABLED=0 go test -c -o "$temp_dir/runner.test" ./packages/runner
chmod 0555 "$temp_dir/runner.test"

docker run --rm --init --network none \
  --read-only --tmpfs /tmp:rw,noexec,nosuid,nodev,size=64m \
  --memory=512m --memory-swap=512m --cpus=2 --pids-limit=192 \
  --cap-drop ALL --cap-add SYS_CHROOT --security-opt no-new-privileges \
  --security-opt "seccomp=$PWD/deploy/company/runner-seccomp.json" \
  --mount "type=bind,source=$temp_dir/runner.test,target=/runner.test,readonly" \
  -e WRAPEO_RUNNER_TEST_RUNSC=1 \
  --entrypoint /runner.test "$image" -test.run '^TestRunscIntegration$' -test.v
