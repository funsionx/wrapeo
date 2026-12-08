#!/usr/bin/env sh
set -eu

: "${WRAPEO_ANALYTICS_DB_PASSWORD:?export a separate Analytics database password}"
script_dir=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
docker compose "$@" exec -T -e WRAPEO_ANALYTICS_DB_PASSWORD postgres \
    psql -X -q -U wrapeo -d wrapeo -v wrapeo_schema=public < "$script_dir/analytics-role.sql"
