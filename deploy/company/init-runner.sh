#!/usr/bin/env sh
set -eu

dir=${1:-.secrets}
umask 077
mkdir -p "$dir"
chmod 0700 "$dir"
temp=''
trap '[ -z "$temp" ] || rm -f "$temp"' 0
for name in runner-token procedure-key; do
    if [ -e "$dir/$name" ]; then
        test -s "$dir/$name"
        continue
    fi
    temp=$(mktemp "$dir/$name.XXXXXX")
    openssl rand -hex 32 > "$temp"
    # Containers use an unprivileged user. The host directory limits access.
    chmod 0444 "$temp"
    if ! ln "$temp" "$dir/$name" 2>/dev/null; then
        test -s "$dir/$name"
    fi
    rm -f "$temp"
    temp=''
done
