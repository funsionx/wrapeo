# Wrapeo

Wrapeo is a shared catalog of small, versioned programs for teams and AI agents. Publish a procedure once, find it by what it does, and run it with new inputs whenever you need it. The run history records which version ran and what it returned.

Suppose your team agrees on a shipping formula. The author publishes it as `delivery-quote`. A colleague or an agent searches for “delivery cost,” supplies the parcel weight, and gets a quote. When rates change, the author can test a candidate on the same input before making it active.

## How it works

1. **Publish.** A procedure has two files. `wrapeo.json` holds its name, description, and input and output schemas. `main.mjs` contains the JavaScript function.
2. **Find and run.** The `wrapeo` command-line tool searches the catalog, downloads a specific version, and runs it with Node.js on the user's or agent's machine.
3. **Inspect.** Wrapeo Core stores packages and run history in PostgreSQL. Use the `run_id` to retrieve the input, version, and result or error.

![Wrapeo architecture showing the client machine, Core, and external services](docs/diagrams/wrapeo-overview.png)

[Editable Draw.io diagram with execution and search flows](docs/diagrams/wrapeo-overview.drawio)

Search uses the procedure name and description by default. The optional hybrid mode adds semantic search through pgvector and a compatible embeddings API. [Hybrid search setup](docs/operations.md#hybrid-search)

## Quick start

You'll need Docker Compose, Go 1.27.1, Node.js 26 on your `PATH`, and `openssl`. Run these commands from the repository root. The local `.env.demo` file keeps the installation token and database password for subsequent starts.

```sh
if [ ! -f .env.demo ]; then
  (
    umask 077
    printf 'WRAPEO_TOKEN=%s\nWRAPEO_POSTGRES_PASSWORD=%s\n' \
      "$(openssl rand -hex 32)" "$(openssl rand -hex 32)" > .env.demo
  )
fi
set -a
. ./.env.demo
set +a
export WRAPEO_PORT="${WRAPEO_PORT:-8080}"
export WRAPEO_URL="http://127.0.0.1:$WRAPEO_PORT"

docker compose --env-file .env.demo -p wrapeo-demo up --build --wait
mkdir -p bin
go build -trimpath -o bin/wrapeo ./cmd/wrapeo
```

If port `8080` is in use, set `WRAPEO_PORT` before running the commands. Compose starts Core and PostgreSQL. Node.js runs procedures on the client machine.

Create and publish the delivery quote example.

```sh
proc_dir="$(mktemp -d)"
cat > "$proc_dir/wrapeo.json" <<'JSON'
{
  "slug": "delivery-quote",
  "description": "Calculate the delivery cost from the parcel weight",
  "format_version": 1,
  "runtime": "node26-esm",
  "input_schema": {
    "type": "object",
    "properties": {"weight_kg": {"type": "number", "minimum": 0}},
    "required": ["weight_kg"]
  },
  "output_schema": {
    "type": "object",
    "properties": {"currency": {"const": "USD"}, "total": {"type": "number"}},
    "required": ["currency", "total"]
  }
}
JSON
cat > "$proc_dir/main.mjs" <<'JS'
export async function run({weight_kg}) {
  return {currency: "USD", total: 5 + 2 * weight_kg};
}
JS
printf '%s\n' '{"weight_kg":2}' > "$proc_dir/input.json"

./bin/wrapeo publish "$proc_dir"
./bin/wrapeo find "delivery cost"
./bin/wrapeo run delivery-quote --input "$proc_dir/input.json"
```

`find` returns the `delivery-quote` procedure. The run completes with status `succeeded` and output `{"currency":"USD","total":9}`. Run `./bin/wrapeo inspect RUN_ID` with the returned `run_id` to read the saved record.

## Update a procedure

The first publication becomes the active version used by a regular `run`. Edit the example files, publish a candidate, and try it on the same input. Replace `FIRST_ID` and `CANDIDATE_ID` with the version IDs returned by the respective publications.

```sh
./bin/wrapeo publish "$proc_dir" --parent FIRST_ID
./bin/wrapeo run delivery-quote --input "$proc_dir/input.json" --version CANDIDATE_ID
./bin/wrapeo activate delivery-quote CANDIDATE_ID --expect FIRST_ID
./bin/wrapeo runs delivery-quote --limit 20
```

`activate` checks the expected active version before switching. Future runs use the newly active version, while earlier runs retain their original `version_id`. Pass the returned `next_cursor` to `wrapeo runs delivery-quote --cursor CURSOR` for the next page. Run `wrapeo pull delivery-quote` to download the active package into an empty directory.

Procedures run with the permissions of the user who starts the CLI. Run code you trust. Core stores run inputs and outputs in the journal. [Execution and troubleshooting](docs/operations.md#troubleshoot-a-run)

## Documentation

- [Codebase guide](docs/development.md) covers the entry points, request flows, and integration tests.
- [Operations guide](docs/operations.md) covers configuration, troubleshooting, hybrid search, and telemetry.
- [OpenAPI](api/openapi.yaml) defines the HTTP API, procedure packages, and run history.
