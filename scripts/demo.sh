#!/usr/bin/env sh
set -eu

package=examples/demo-checklist
slug=demo-checklist

printf '\n%s\n' 'Publish the example'
receipt=$(sh scripts/wrapeo-local.sh publish "$package")
printf '%s\n' "$receipt"
version=$(printf '%s' "$receipt" | node -p 'JSON.parse(require("node:fs").readFileSync(0, "utf8")).version_id')

printf '\n%s\n' 'Find the procedure'
sh scripts/wrapeo-local.sh find "$slug"

printf '\n%s\n' 'Run the published version locally'
sh scripts/wrapeo-local.sh run "$slug" --input "$package/input.json" --version "$version"

printf '\n%s\n' 'Read the latest entry in the run history'
sh scripts/wrapeo-local.sh runs "$slug" --limit 1
