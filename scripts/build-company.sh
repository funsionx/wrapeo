#!/usr/bin/env bash
set -euo pipefail

output=${1:?provide an output directory}
revision=${2:?provide the release version}
core_image=${3:?provide the Core image reference}
analytics_image=${4:-}
runner_image=${5:-wrapeo-runner:local}
[[ $revision =~ ^[a-zA-Z0-9][a-zA-Z0-9._-]*$ ]]
[[ $core_image =~ ^[a-zA-Z0-9][a-zA-Z0-9./_:@-]*$ ]]

mkdir -p "$output"
staging=$(mktemp -d)
trap 'rm -rf "$staging"' EXIT
bundle="wrapeo-company-$revision"
mkdir "$staging/$bundle"
cp deploy/company/{compose.yaml,compose.core.yaml,compose.external.yaml,compose.analytics.yaml,compose.runner.yaml,compose.runner-base.yaml,runner-seccomp.json,runner-seccomp.LICENSE,.env.example,README.md,init-env.sh,init-runner.sh,provision-analytics.sh,analytics-role.sql} "$staging/$bundle/"
cp compose.hybrid.yaml LICENSE "$staging/$bundle/"
printf '\nWRAPEO_CORE_IMAGE=%s\n' "$core_image" >> "$staging/$bundle/.env.example"
[[ $runner_image =~ ^[a-zA-Z0-9][a-zA-Z0-9./_:@-]*$ ]]
printf 'WRAPEO_RUNNER_IMAGE=%s\n' "$runner_image" >> "$staging/$bundle/.env.example"
if [[ -n $analytics_image ]]; then
    [[ $analytics_image =~ ^[a-zA-Z0-9][a-zA-Z0-9./_:@-]*$ ]]
    printf 'WRAPEO_ANALYTICS_IMAGE=%s\n' "$analytics_image" >> "$staging/$bundle/.env.example"
fi
COPYFILE_DISABLE=1 tar -czf "$output/$bundle.tar.gz" -C "$staging" "$bundle"
