# Operate Wrapeo

A basic installation runs Core and PostgreSQL. The CLI connects to Core over HTTP and runs procedures on the client machine. [Agent quick start](../README.md#quick-start)

For a company server, use the release Compose bundle. It supports bundled or company-managed PostgreSQL and an optional admin dashboard for procedures, versions, and run history. [Company installation](../deploy/company/README.md)

## Run Core locally

Start the services and build the CLI from the repository root. Docker Compose and `openssl` are needed for startup, Go 1.27.1 for the CLI build, and Node.js 26 for running procedures.

```sh
make up
make cli
```

For a Core-only setup, use the installation token generated in the private `.env.local` file. Load just that token into your shell and point the CLI to the port published by Compose. The explicit URL and token pair is enough to authenticate.

```sh
export WRAPEO_URL=http://127.0.0.1:8080
export WRAPEO_TOKEN="$(sed -n 's/^WRAPEO_TOKEN=//p' .env.local)"
./bin/wrapeo auth status
```

Existing checkouts with `.env.demo` and no `.env.local` reuse the original credentials and Compose project. Read the token from `.env.demo` in that case. Use the same `COMPOSE_PROJECT_NAME` for subsequent commands if you previously chose a custom project name.

### Include the admin dashboard

Use `make analytics-up` to start Core, PostgreSQL, and Analytics together. It creates an `admin` account and prints the dashboard URL and the password file path. On a fresh checkout the default dashboard address is `http://127.0.0.1:3000` and the password file is `.wrapeo-local/wrapeo-local/admin-password`. Sign in and issue a scoped agent token to use with the CLI. [Step-by-step local example](../README.md#try-locally)

Open the printed dashboard URL before signing in. The sign-in page redirects local hostname aliases on the same port to that address. The form accepts submissions from the configured origin.

If `auth login` returns HTTP 401, Core rejected the credential it received. The login command uses `WRAPEO_TOKEN` from the current shell when set. Run `unset WRAPEO_URL WRAPEO_TOKEN` and retry using a current token from **Agent tokens** at the hidden prompt. For a terminal without a keychain, inject `WRAPEO_TOKEN` as described under CLI authentication.

Use `WRAPEO_ANALYTICS_PORT=3001 make analytics-up` to choose a different port. Rerunning the command recreates the Analytics container with the saved credentials and starts fresh browser sessions. Run `make down` to stop the local stack and keep its database volume.

Set `COMPOSE_PROJECT_NAME` to run a separate local stack. Choose distinct `WRAPEO_PORT` and `WRAPEO_ANALYTICS_PORT` values when running stacks side by side, and use the same project name with `make down`.

## Configuration

- `WRAPEO_TOKEN` configures the installation credential on Core. On the CLI, the same variable can hold an individual agent token. Put Core behind an HTTPS endpoint for remote access.
- `WRAPEO_CANDIDATE_TOKEN` is an optional separate credential for the Analytics server. It can publish source edits as candidates. [Publication setup](../deploy/company/README.md#enable-candidate-publication)
- `WRAPEO_AGENT_ADMIN_TOKEN` is an optional server credential used by Analytics to manage agent tokens and procedure access in Core. `WRAPEO_ANALYTICS_TOKEN_ADMINS` lists the Analytics accounts allowed to manage them. [Agent token setup](../deploy/company/README.md#enable-agent-tokens)
- `WRAPEO_POSTGRES_PASSWORD` sets the PostgreSQL password in Compose. Reuse it when restarting an existing database volume.
- `WRAPEO_PORT` sets the host port for Compose and defaults to `8080`. Set `WRAPEO_URL` for the CLI, which defaults to `http://127.0.0.1:8080`.
- `WRAPEO_LISTEN_ADDR` sets the address for standalone Core and defaults to `127.0.0.1:8080`. Compose listens on `0.0.0.0:8080` inside the container and publishes the host port on loopback.
- `WRAPEO_DATABASE_URL` connects Core to an external PostgreSQL database. The base Compose file sets `PGHOST`, `PGDATABASE`, `PGUSER`, `PGPASSWORD`, and `PGSSLMODE` for its own database.
- `WRAPEO_RUN_TIMEOUT` budgets registration and execution. The default is 30 seconds. Values from 1 ms to 5 minutes are accepted.

## Authenticate the CLI

1. Sign in to Analytics as an authorized token administrator. In **Agent tokens**, issue a named token for the person, agent, or automation that needs it. Choose the permissions and validity period from 1 to 90 days. Copy the token while the page displays it.
2. Set `WRAPEO_TOKEN` in the agent sandbox's secret settings and make it available to each CLI process. On an interactive workstation, run the login command and paste the token at the hidden prompt. `--token-stdin` reads one token from a secret provider on stdin. The prompted and stdin modes require a working OS keychain.
3. Run `wrapeo auth login --url https://core.example.com`. It presents the existing token to Core and prints the identity and permissions returned by Core. Login remembers the verified Core URL. In environment mode the CLI saves a fingerprint for that token and URL, and the token stays in the sandbox secret store. Run login again when you replace the injected token. On a workstation with a keychain, the keychain holds the token.

Run `wrapeo auth status` to recheck the credential with Core. Run `wrapeo auth logout` to remove local login state and its keychain entry. In environment mode, also remove the injected secret to prevent further use. To disable a token for everyone who holds it, revoke it in Analytics. Core checks expiration and revocation when authenticating each request.

For CI, setting both `WRAPEO_URL` and `WRAPEO_TOKEN` connects directly without a login profile. The pair takes precedence over a saved login. Managed agent tokens require HTTPS except on loopback.

| Scope | Allows |
| --- | --- |
| `catalog:read` | Find procedures and download their source and manifests. |
| `runs:execute` | Register, report and inspect runs owned by this token. `wrapeo run` also needs `catalog:read` to fetch the package. |
| `versions:publish` | Publish new procedures and candidate versions. The first version of a new procedure becomes active immediately. |
| `versions:activate` | Switch the active version of an existing procedure. |

Scope permissions apply across unprotected procedures. Runs belong to the token that registered them. A replacement token starts with its own journal access. Administrators can inspect prior runs in Analytics.

### Protect a procedure

1. In Analytics, sign in with an account listed in `WRAPEO_ANALYTICS_TOKEN_ADMINS`.
2. Open **Procedures**, choose the procedure, and enable protection in its access settings. An outlined lock identifies it in the catalog.
3. Grant an eligible agent token access to the exact version you want it to use. The CLI needs `catalog:read` to find and download the package and `runs:execute` to run it. To run an approved older version explicitly, pass `--version VERSION_ID`.

Search only shows the active version when the caller can access it. Activating a new version requires a new grant for agents who should use it. Revoking a grant blocks future downloads and access to the journal for that version. A locally downloaded copy remains on the client. Turning protection off makes the procedure available under the ordinary token scopes and clears its grants.

Installation operators can publish and activate protected versions. Analytics users authorized to edit source can publish a candidate using the dedicated editor credential. New procedures start unprotected. For sensitive source, publish a harmless initial version, enable protection, then publish the sensitive version as a candidate. In hybrid mode protected procedures use lexical matching and Core skips them for background embedding. If an embedding request is already in progress, retry enabling protection after it finishes. Embeddings already sent to a provider before protection may still be retained by that provider. Hybrid search can send free-text queries to the configured provider.

### Run a procedure with an API credential

A protected `core-http-v1` procedure declares a connection name in its manifest. Core performs an authenticated GET to the single endpoint configured for that version. It reads the token from a server-side file and returns only the configured fields from the response. The CLI uses the ordinary `run` command, and Analytics manages access through the procedure's existing version grants.

For a complete local walkthrough with a test API and generated credentials, follow the [account summary CLI example](../examples/account-summary/README.md).

1. Publish the [account summary example](../examples/account-summary) and keep the returned `version_id`. The package contains a connection name and schemas. Its required `main.mjs` file documents the operation.
2. Enable **Protection** in Analytics and grant the chosen agent token access to that version. Give the token `catalog:read` and `runs:execute`.
3. Configure the endpoint and bearer token file on Core following the [company setup](../deploy/company/README.md#configure-a-procedure-connection). Run the procedure with the granted agent token.

```sh
wrapeo run account-summary --input '{"month":"2026-11"}'
```

The pilot accepts named scalar query parameters and projects named scalar fields from a JSON response. A connection is bound to the exact version ID and manifest connection name. An operator must configure a new version before it can call the provider. A granted agent token is required to start a Core HTTP run. Disabling protection blocks new calls and keeps previous Core HTTP journal entries restricted to their existing grants, which are cleared when protection is removed. Revocation blocks new runs and journal access. Requests already in flight can finish.

Core dispatches the operation once per run ID at the application level. A replay returns the saved record. If Core stops before completing the record, an unfinished run eventually shows as `unknown`.

## CLI help and hints

Use `wrapeo --help` to list the commands. `wrapeo COMMAND --help` shows the syntax, a short example, and what the command returns.
Use `wrapeo find --help --json` to search for the literal text `--help`.

Successful catalog and run commands write JSON to stdout and keep stderr quiet by default. To see one suggested next step in stderr, pass `--hint` before the command or at the end of its arguments.

```sh
wrapeo --hint publish ./weather-outlook
wrapeo find "weather forecast" --hint
```

An empty search still returns `[]`. Common recoverable errors include a single hint in stderr. For example, after a `409` on activation, use `wrapeo find SLUG` to check the current `version_id` before retrying.

## Troubleshoot a run

- `--input` accepts a file path or a JSON value. In a shell, quote inline JSON as one argument, for example `--input '{"days":3}'`. An existing file takes precedence if its name also parses as JSON.
- `wrapeo inspect RUN_ID` shows the pinned version, input, and result or error.
- `wrapeo run` prints JSON to stdout. A run marked `failed` or `unknown` also writes a diagnostic to stderr and exits with a nonzero code.
- If acknowledgement fails after three delivery attempts, the CLI prints a receipt containing only the `run_id`. Use `inspect` to check whether Core received the registration or result.
- An unfinished run shown as `unknown` after its deadline has no `finished_at` and can still receive a late result. Both `unknown` and `failed` can follow an external side effect, for example when the procedure calls an API and then encounters an error.

Procedures receive their declared variables from the CLI environment and run with the caller's filesystem and network permissions. Run code you trust. Core stores inputs and outputs in the journal, up to 1 MiB per value. [Run API](../api/openapi.yaml)

## Update a procedure

The first publication becomes active. To change it, edit the source or manifest and publish a candidate against the original version. Set `FIRST_ID` and `CANDIDATE_ID` to the actual version IDs, and use the same input for both runs.

```sh
wrapeo publish ./weather-outlook --parent FIRST_ID
wrapeo run weather-outlook --input input.json --version CANDIDATE_ID
wrapeo activate weather-outlook CANDIDATE_ID --expect FIRST_ID
wrapeo runs weather-outlook --limit 20
```

Activation checks the expected active version before switching. Earlier runs retain their pinned version IDs. Pass `next_cursor` to `wrapeo runs weather-outlook --cursor CURSOR` for the next page. Use `wrapeo pull weather-outlook` in an empty directory to download the active package.

## Hybrid search

The default is lexical search. Setting `WRAPEO_SEARCH_MODE=hybrid` adds semantic search. Core indexes active procedures in the background and returns lexical results while no vectors are ready or if the embeddings provider fails. An exact slug still ranks first.

Run the Compose commands below with your installation's project name and environment file. Set these Compose options for the local project created by `make up`.

```sh
export COMPOSE_PROJECT_NAME=wrapeo-local
export COMPOSE_ENV_FILES=.env.local
```

### Configure an embeddings provider

For local Ollama, start with `ollama pull bge-m3`. Set the model revision to the value from `ollama list` and update it when you change the model weights. The cosine threshold in this example is a starting point to test against your catalog.

```sh
export WRAPEO_EMBEDDING_BASE_URL=http://host.docker.internal:11434/v1
export WRAPEO_EMBEDDING_MODEL=bge-m3
export WRAPEO_EMBEDDING_DIMENSIONS=1024
export WRAPEO_EMBEDDING_REVISION="$(ollama list | awk '$1 == "bge-m3:latest" {print $2}')"
export WRAPEO_SEARCH_MIN_COSINE=0.5
```

On Docker Desktop, `host.docker.internal` resolves to the host from the Core container. Use `http://127.0.0.1:11434/v1` when Core runs directly on the same host, or `http://ollama:11434/v1` when Ollama is accessible on the same Docker network. On Linux, you can map `host.docker.internal:host-gateway` in Core's `extra_hosts` and bind Ollama to an interface reachable from Compose.

The following command tests local Ollama from the Compose network.

```sh
docker run --rm --network "${COMPOSE_PROJECT_NAME:-wrapeo}_default" curlimages/curl -fsS \
  "$WRAPEO_EMBEDDING_BASE_URL/embeddings" \
  -H 'Content-Type: application/json' \
  --data '{"model":"bge-m3","input":"Connection check","encoding_format":"float"}'
```

Any provider with a compatible `POST /embeddings` endpoint can be configured. Set the API base URL without the final `/embeddings` segment and supply the model, dimensions, revision, and threshold. If the endpoint requires a bearer token, supply `WRAPEO_EMBEDDING_API_KEY` to Core. A public endpoint with a token must use HTTPS. As one example, OpenRouter can use `https://openrouter.ai/api/v1` with `openai/text-embedding-3-small` and 1536 dimensions. Core sends search text and procedure cards containing the slug and the beginning of the description to the configured provider.

### Start a fresh Compose installation

Set `WRAPEO_TOKEN`, `WRAPEO_POSTGRES_PASSWORD`, and the model settings. Start PostgreSQL, enable the extension in the Wrapeo database, and then start Core.

```sh
docker compose -f compose.yaml -f compose.hybrid.yaml up -d --wait postgres
docker compose -f compose.yaml -f compose.hybrid.yaml exec -T postgres \
  psql -U wrapeo -d wrapeo -v ON_ERROR_STOP=1 -c 'CREATE EXTENSION IF NOT EXISTS vector'
docker compose -f compose.yaml -f compose.hybrid.yaml up --build --wait core
```

To return to lexical search while keeping the same database, keep the override and change the search mode when restarting Core.

```sh
WRAPEO_SEARCH_MODE=lexical docker compose -f compose.yaml -f compose.hybrid.yaml up --wait core
```

### Migrate an existing Compose installation

Use the same project name and directory as the original installation. Stop Core, dump the database, and record the version IDs and digests. Restore into a fresh `hybrid-postgres-data` volume. The original `postgres-data` volume stays available.

```sh
docker compose stop core
docker compose exec -T postgres pg_dump -U wrapeo -d wrapeo -Fc > wrapeo-before-hybrid.dump
versions_sql='SELECT id, content_digest FROM procedure_versions ORDER BY id'
docker compose exec -T postgres psql -U wrapeo -d wrapeo -v ON_ERROR_STOP=1 \
  -Atc "$versions_sql" > wrapeo-before-hybrid.versions
docker compose -f compose.yaml -f compose.hybrid.yaml up -d --wait postgres
docker compose -f compose.yaml -f compose.hybrid.yaml exec -T postgres \
  psql -U wrapeo -d wrapeo -v ON_ERROR_STOP=1 -c 'CREATE EXTENSION IF NOT EXISTS vector'
docker compose -f compose.yaml -f compose.hybrid.yaml exec -T postgres \
  pg_restore -U wrapeo -d wrapeo --exit-on-error --no-owner < wrapeo-before-hybrid.dump
docker compose -f compose.yaml -f compose.hybrid.yaml exec -T postgres \
  psql -U wrapeo -d wrapeo -v ON_ERROR_STOP=1 \
  -Atc "$versions_sql" > wrapeo-after-hybrid.versions
diff -u wrapeo-before-hybrid.versions wrapeo-after-hybrid.versions
```

After the comparison succeeds, set the model configuration and run `docker compose -f compose.yaml -f compose.hybrid.yaml up --build --wait core`. The worker queues existing active versions for indexing.

### Use an external PostgreSQL database

Give Wrapeo a dedicated database and a role that can run migrations in its own schema. The DBA installs the extension and includes its schema in the application's trusted `search_path`. Here is an example to run in `psql` as the DBA.

```sql
CREATE ROLE wrapeo_app LOGIN;
\password wrapeo_app
CREATE DATABASE wrapeo;
REVOKE CONNECT ON DATABASE wrapeo FROM PUBLIC;
GRANT CONNECT ON DATABASE wrapeo TO wrapeo_app;
\connect wrapeo
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
CREATE EXTENSION vector WITH SCHEMA public;
GRANT USAGE ON SCHEMA public TO wrapeo_app;
CREATE SCHEMA wrapeo_app AUTHORIZATION wrapeo_app;
ALTER ROLE wrapeo_app IN DATABASE wrapeo SET search_path = wrapeo_app, public;
```

Set `WRAPEO_TOKEN`, `WRAPEO_SEARCH_MODE=hybrid`, the model settings, and your TLS-enabled `WRAPEO_DATABASE_URL` in `.env.wrapeo-core`. If the database uses a private CA, mount its certificate in the container and set `sslrootcert` in the DSN.

```sh
docker build -f packages/core/Dockerfile -t wrapeo-core:local .
docker run --name wrapeo-core --env-file .env.wrapeo-core \
  -e WRAPEO_LISTEN_ADDR=0.0.0.0:8080 \
  -p 127.0.0.1:8080:8080 wrapeo-core:local
```

### Measure search quality

Set `WRAPEO_TEST_HYBRID_DATABASE_URL` to a disposable database with `vector`, `WRAPEO_TEST_MODEL_URL` to the Ollama API URL ending in `/v1`, and `WRAPEO_TEST_MODEL_REVISION` to the BGE-M3 revision. Run `go test -count=1 -v ./integration -run '^TestHybridQuality$'`. Set `WRAPEO_TEST_QUALITY_REPORT` to save the evaluated queries, rankings, latencies, and indexing measurements as JSON.

## Telemetry and builds

Set `OTEL_EXPORTER_OTLP_ENDPOINT` for CLI and Core to export traces and metrics over OTLP HTTP/protobuf. Compose passes the value into Core. If the collector runs on the Docker Desktop host, use `http://host.docker.internal:4318` from Core and `http://127.0.0.1:4318` from CLI. Set `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` and `OTEL_EXPORTER_OTLP_METRICS_ENDPOINT` with full paths for separate endpoints.

The `wrapeo.run` trace shows package fetch, registration, local execution, and result delivery. A separate span measures the module import and `run(input)` call. The `wrapeo.operation.duration` histogram reports durations by operation. Run `WRAPEO_BENCHMARK=1 go test -count=1 -v ./integration -run '^TestMVPLatency$'` with `WRAPEO_TEST_DATABASE_URL` set to measure search and registration latency locally.

CI bundles the tested Core and Analytics images, the company Compose bundle, and Linux and macOS CLI archives for amd64 and arm64 under the revision SHA. Tagged releases publish the images separately from the company and CLI downloads. Run `./scripts/build-cli.sh ./dist REVISION` to build CLI archives locally.
