#!/usr/bin/env sh
set -eu

project=${1:?provide the Compose project name}
env_file=${2:?provide the Compose environment file}
state=${3:?provide the local state directory}
unset WRAPEO_TOKEN WRAPEO_POSTGRES_PASSWORD WRAPEO_CANDIDATE_TOKEN WRAPEO_AGENT_ADMIN_TOKEN
case "$project" in
    [!a-z0-9]* | *[!a-z0-9_-]*)
        printf '%s\n' 'COMPOSE_PROJECT_NAME must be a lowercase Compose project name.' >&2
        exit 1
        ;;
esac

umask 077
mkdir -p "$state"
temp_file=''
trap '[ -z "$temp_file" ] || rm -f "$temp_file"' 0

for secret in db-password admin-password candidate.env agent-admin.env; do
    if [ ! -s "$state/$secret" ]; then
        temp_file=$(mktemp "$state/$secret.XXXXXX")
        value=$(openssl rand -hex 32)
        case "$secret" in
            candidate.env) printf 'WRAPEO_CANDIDATE_TOKEN=%s\n' "$value" > "$temp_file" ;;
            agent-admin.env) printf 'WRAPEO_AGENT_ADMIN_TOKEN=%s\n' "$value" > "$temp_file" ;;
            *) printf '%s\n' "$value" > "$temp_file" ;;
        esac
        if ! ln "$temp_file" "$state/$secret" 2>/dev/null && [ ! -s "$state/$secret" ]; then
            printf 'Could not initialize %s. Check its permissions or remove the empty file.\n' "$state/$secret" >&2
            exit 1
        fi
        rm -f "$temp_file"
        temp_file=''
    fi
done

WRAPEO_ANALYTICS_DB_PASSWORD=$(cat "$state/db-password")
sh deploy/company/init-runner.sh "$state"
export WRAPEO_RUNNER_TOKEN_PATH="$PWD/$state/runner-token"
export WRAPEO_SECRET_KEY_PATH="$PWD/$state/procedure-key"
export WRAPEO_RUNNER_IMAGE="wrapeo-runner:$project"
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
export WRAPEO_ANALYTICS_TOKEN_ADMINS=admin

docker build -t "$WRAPEO_ANALYTICS_IMAGE" packages/analytics
temp_file=$(mktemp "$state/admins.XXXXXX")
docker run --rm -i --entrypoint node "$WRAPEO_ANALYTICS_IMAGE" \
    /app/scripts/hash-password.mjs admin < "$state/admin-password" > "$temp_file"
chmod 0444 "$temp_file"
mv -f "$temp_file" "$WRAPEO_ANALYTICS_ADMINS_FILE"
temp_file=''

set -- --env-file "$env_file" --env-file "$state/candidate.env" --env-file "$state/agent-admin.env" -p "$project" -f compose.yaml -f deploy/company/compose.analytics.yaml
docker compose "$@" up -d --build --wait runner
sh deploy/company/provision-analytics.sh "$@"
docker compose "$@" up -d --wait --no-deps --force-recreate analytics
printf 'Analytics: %s\nUsername: admin\nPassword file: %s/admin-password\n' "$WRAPEO_ANALYTICS_ORIGIN" "$state"
