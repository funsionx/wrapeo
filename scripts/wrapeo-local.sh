#!/usr/bin/env sh
set -eu

root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
project=${DEMO_PROJECT:-wrapeo-demo}
if [ ! -f "$root/.env.demo" ] || [ ! -x "$root/bin/wrapeo" ]; then
    printf '%s\n' 'Run make demo, or run make up and make cli from the repository root.' >&2
    exit 1
fi

if ! address=$(env -u WRAPEO_TOKEN -u WRAPEO_POSTGRES_PASSWORD -u WRAPEO_CANDIDATE_TOKEN docker compose \
    --env-file "$root/.env.demo" -p "$project" -f "$root/compose.yaml" port core 8080); then
    address=''
fi
case "$address" in
    127.0.0.1:[0-9]*) ;;
    *) printf '%s\n' 'Start the local Core with make up using the same DEMO_PROJECT.' >&2; exit 1 ;;
esac

# Read the generated token inside the clean environment so credentials never appear in argv.
exec env -i PATH="$PATH" sh -eu -c '
    root=$1
    WRAPEO_URL="http://$2"
    shift 2
    WRAPEO_TOKEN=""
    while IFS= read -r line || [ -n "$line" ]; do
        case "$line" in WRAPEO_TOKEN=*) WRAPEO_TOKEN=${line#WRAPEO_TOKEN=} ;; esac
    done < "$root/.env.demo"
    if [ -z "$WRAPEO_TOKEN" ]; then
        printf "%s\n" "The local installation token is missing from .env.demo." >&2
        exit 1
    fi
    export WRAPEO_URL WRAPEO_TOKEN
    exec "$root/bin/wrapeo" "$@"
' wrapeo-local "$root" "$address" "$@"
