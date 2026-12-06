#!/usr/bin/env sh
set -eu

dir=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
sh "$dir/init-runner.sh" "$dir/.secrets"
if [ -e "$dir/.env" ]; then
    printf '%s\n' 'Using the existing .env.'
    exit 0
fi

umask 077
temp=$(mktemp "$dir/.env.XXXXXX")
trap 'rm -f "$temp"' 0
while IFS= read -r line || [ -n "$line" ]; do
    case "$line" in
        WRAPEO_TOKEN= | WRAPEO_POSTGRES_PASSWORD=)
            value=$(openssl rand -hex 32)
            printf '%s%s\n' "$line" "$value"
            ;;
        *) printf '%s\n' "$line" ;;
    esac
done < "$dir/.env.example" > "$temp"
if ln "$temp" "$dir/.env" 2>/dev/null; then
    printf '%s\n' 'Created .env with private installation credentials.'
else
    test -f "$dir/.env"
    printf '%s\n' 'Using the existing .env.'
fi
