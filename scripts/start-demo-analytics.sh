#!/usr/bin/env sh
set -eu

project=${1:?provide the Compose project name}
unset WRAPEO_TOKEN WRAPEO_POSTGRES_PASSWORD WRAPEO_CANDIDATE_TOKEN
case "$project" in
    [!a-z0-9]* | *[!a-z0-9_-]*)
        printf '%s\n' 'DEMO_PROJECT must be a lowercase Compose project name.' >&2
        exit 1
        ;;
esac

state=".wrapeo-demo/$project"
umask 077
mkdir -p "$state"
temp_file=''
trap '[ -z "$temp_file" ] || rm -f "$temp_file"' 0

for secret in db-password admin-password candidate.env; do
    if [ ! -s "$state/$secret" ]; then
        temp_file=$(mktemp "$state/$secret.XXXXXX")
        value=$(openssl rand -hex 32)
        if [ "$secret" = candidate.env ]; then
            printf 'WRAPEO_CANDIDATE_TOKEN=%s\n' "$value" > "$temp_file"
        else
            printf '%s\n' "$value" > "$temp_file"
        fi
        if ! ln "$temp_file" "$state/$secret" 2>/dev/null && [ ! -s "$state/$secret" ]; then
            printf 'Could not initialize %s. Check its permissions or remove the empty file.\n' "$state/$secret" >&2
            exit 1
        fi
        rm -f "$temp_file"
        temp_file=''
    fi
done

WRAPEO_ANALYTICS_DB_PASSWORD=$(cat "$state/db-password")
export WRAPEO_ANALYTICS_DB_PASSWORD
export WRAPEO_ANALYTICS_DATABASE_URL="postgres://wrapeo_analytics:$WRAPEO_ANALYTICS_DB_PASSWORD@postgres:5432/wrapeo?sslmode=disable"
export WRAPEO_ANALYTICS_IMAGE="wrapeo-analytics:$project"
export WRAPEO_ANALYTICS_PORT="${WRAPEO_ANALYTICS_PORT:-3000}"
export WRAPEO_ANALYTICS_ORIGIN=http://127.0.0.1
if [ "$WRAPEO_ANALYTICS_PORT" != 80 ]; then
    WRAPEO_ANALYTICS_ORIGIN="$WRAPEO_ANALYTICS_ORIGIN:$WRAPEO_ANALYTICS_PORT"
fi
export WRAPEO_ANALYTICS_ADMINS_FILE="$PWD/$state/admins.json"
export WRAPEO_ANALYTICS_CORE_URL=http://core:8080
export WRAPEO_ANALYTICS_PUBLISHERS=admin

docker build -t "$WRAPEO_ANALYTICS_IMAGE" packages/analytics
temp_file=$(mktemp "$state/admins.XXXXXX")
docker run --rm -i --entrypoint node "$WRAPEO_ANALYTICS_IMAGE" \
    /app/scripts/hash-password.mjs admin < "$state/admin-password" > "$temp_file"
chmod 0444 "$temp_file"
mv -f "$temp_file" "$WRAPEO_ANALYTICS_ADMINS_FILE"
temp_file=''

set -- --env-file .env.demo --env-file "$state/candidate.env" -p "$project" -f compose.yaml -f deploy/company/compose.analytics.yaml
docker compose "$@" up -d --build --wait core
sh deploy/company/provision-analytics.sh "$@"
docker compose "$@" up -d --wait --no-deps --force-recreate analytics
printf 'Analytics: %s\nUsername: admin\nPassword file: %s/admin-password\n' "$WRAPEO_ANALYTICS_ORIGIN" "$state"
