# Operate Wrapeo

A basic installation runs Core, PostgreSQL, and Runner. The CLI connects to Core over HTTP. Runner executes procedures on company infrastructure. [Agent quick start](../README.md#quick-start)

For a company server, use the release Compose bundle. It supports bundled or company-managed PostgreSQL and an optional admin dashboard for procedures, versions, and run history. [Company installation](../deploy/company/README.md)

## Run Core locally

Start the services and build the CLI from the repository root. Startup uses Docker Compose with Linux containers and `openssl`. The CLI build uses Go 1.27.1.

```sh
make up
make cli
```

For a setup without Analytics, use the installation token generated in the private `.env.local` file. Load just that token into your shell and point the CLI to the port published by Compose. The explicit URL and token pair is enough to authenticate.

```sh
export WRAPEO_URL=http://127.0.0.1:8080
export WRAPEO_TOKEN="$(sed -n 's/^WRAPEO_TOKEN=//p' .env.local)"
./bin/wrapeo auth status
```

Existing checkouts with `.env.demo` and no `.env.local` reuse the original credentials and Compose project. Read the token from `.env.demo` in that case. Use the same `COMPOSE_PROJECT_NAME` for subsequent commands if you previously chose a custom project name.

### Include the admin dashboard

Use `make analytics-up` to start Core, PostgreSQL, Runner, and Analytics together. It creates an `admin` account and prints the dashboard URL and the password file path. On a fresh checkout the default dashboard address is `http://127.0.0.1:3000` and the password file is `.wrapeo-local/wrapeo-local/admin-password`. Sign in and issue a scoped agent token to use with the CLI. [Step-by-step local example](../README.md#try-locally)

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
| `runs:execute` | Submit and inspect runs owned by this token. |
| `versions:publish` | Publish new procedures and candidate versions. The first version of a new procedure becomes active immediately. |
| `versions:activate` | Switch the active version of an existing procedure. |

Scope permissions apply across unprotected procedures. Runs belong to the token that registered them. A replacement token starts with its own journal access. Administrators can inspect prior runs in Analytics.

### Protect a procedure

1. In Analytics, sign in with an account listed in `WRAPEO_ANALYTICS_TOKEN_ADMINS`.
2. Open **Procedures**, choose the procedure, and enable protection in its access settings. An outlined lock identifies it in the catalog.
3. Grant an eligible agent token access to the exact version you want it to use. The CLI needs `catalog:read` to find and download the package and `runs:execute` to run it. To run an approved older version explicitly, pass `--version VERSION_ID`.

Search only shows the active version when the caller can access it. Activating a new version requires a new grant for agents who should use it. Revoking a grant blocks future downloads and access to the journal for that version. A locally downloaded copy remains on the client. Turning protection off makes versions without credential operations available under the ordinary token scopes and clears their grants. Credential versions retain their protection and exact-version grants.

Installation operators can publish and activate protected versions. Analytics users authorized to edit source can publish a candidate using the dedicated editor credential. New procedures start unprotected. For sensitive source, publish a harmless initial version, enable protection, then publish the sensitive version as a candidate. In hybrid mode protected procedures use lexical matching and Core skips them for background embedding. If an embedding request is already in progress, retry enabling protection after it finishes. Embeddings already sent to a provider before protection may still be retained by that provider. Hybrid search can send free-text queries to the configured provider.

### Remove a procedure or clear revoked tokens

Use the trash icon on a procedure card and confirm the removal. The procedure leaves the catalog and its stored credentials are deleted. Historical runs remain available in Analytics, and the slug stays reserved.

In **Agent tokens**, use **Clear revoked tokens** to remove revoked entries from the list. Their previous run ownership remains in the journal.

### Run a procedure with an API credential

1. Publish a manifest that declares an operation and a named reference such as `$SOME_TOKEN`. Open the procedure in Analytics. Approve its destination, accepted parameters, and returned fields, then grant the agent token access to the version.
2. In **Agent tokens**, create a **One-time setup link** for the bearer token the agent uses. Open the link yourself, select the procedure, and save the provider token in the form. The setup link is single-use and expires after 15 minutes.
3. Run the procedure with the same Wrapeo token. Keep the provider token in the Analytics form.

```sh
wrapeo run github-profile --input '{}'
```

Saving a new value rotates the credential for that person. Revoking the grant blocks subsequent execution and provider requests. A request already in flight can finish. Changes to an operation contract require approval of the new version and a new credential entry for that contract. [GitHub profile walkthrough](../examples/github-profile/README.md) · [Custom billing API example](../examples/account-summary/README.md)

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
- The CLI makes up to three submission attempts with the same run ID and input. For retryable responses, it waits at least as long as `Retry-After` specifies. It skips a retry when that delay would use up the remaining request time.
- If Core explicitly refuses admission on every attempt, stderr reports the refusal and the CLI prints a receipt containing the `run_id`. If an attempt might have been accepted or the CLI cannot confirm its result, use `wrapeo inspect RUN_ID` before starting another run.
- A `queued` run is waiting for capacity. A server run that may have started but lost its lease or result becomes `unknown`. Check the external service before rerunning a procedure whose first invocation may have had a side effect.

Procedures receive the submitted JSON and execute in Runner. They can use public JSON HTTPS GET through `fetch` and approved credential operations through `ctx.request`. Replace old `required_env` manifests with explicit input or approved operations before migrating them. Core stores inputs and outputs in the journal, up to 1 MiB per value. [Run API](../api/openapi.yaml)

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

For a company package, follow [Add hybrid search](../deploy/company/README.md#add-hybrid-search). From the repository root, initialize the Runner credentials, set `WRAPEO_TOKEN`, `WRAPEO_POSTGRES_PASSWORD`, `WRAPEO_SEARCH_MODE=hybrid`, and the embeddings provider settings in `.env` or export them in the shell, then start PostgreSQL before Core and Runner.

```sh
sh deploy/company/init-runner.sh .secrets
docker compose -f compose.yaml -f compose.hybrid.yaml up -d --wait postgres
docker compose -f compose.yaml -f compose.hybrid.yaml exec -T postgres \
  psql -X -U wrapeo -d wrapeo -v ON_ERROR_STOP=1 -c 'CREATE EXTENSION IF NOT EXISTS vector'
docker compose -f compose.yaml -f compose.hybrid.yaml up -d --build --wait
```

If continuing an installation created with `make up`, use the original `-p` and `--env-file` options, plus that project's `WRAPEO_RUNNER_TOKEN_PATH`, `WRAPEO_SECRET_KEY_PATH`, and `WRAPEO_RUNNER_IMAGE`. Run `make -n up` to see the paths and options for your project. Preserve the existing credential files. To use lexical search with the hybrid database, keep the same overlays and set `WRAPEO_SEARCH_MODE=lexical` when recreating Core.

### Migrate an existing Compose installation

Keep the original project name, env files, mount paths, and credential material. Schedule a maintenance window, finish in-flight runs, and stop Core, Runner, and Analytics if enabled. Back up into a private directory. Use a fresh `hybrid-postgres-data` volume and keep the original `postgres-data` volume for rollback. The examples below use the base and hybrid files from the repository root or extracted company package. When using `deploy/company` from source, substitute `../../compose.hybrid.yaml`. Carry over any explicit project and environment options in every command. If Analytics is enabled, replace the first `docker compose` command below with `docker compose -f compose.yaml -f compose.analytics.yaml stop core runner analytics`. For a source installation using another Analytics overlay, use its original file and flags.

```sh
set -e
umask 077
backup=$(mktemp -d ./wrapeo-before-hybrid.XXXXXX)
docker compose -f compose.yaml stop core runner
docker compose -f compose.yaml exec -T postgres pg_dump -U wrapeo -d wrapeo -Fc > "$backup/database.dump"
versions_sql='SELECT id, content_digest FROM procedure_versions ORDER BY id'
runs_sql='SELECT id, version_id, status FROM runs ORDER BY id'
docker compose -f compose.yaml exec -T postgres psql -X -U wrapeo -d wrapeo -v ON_ERROR_STOP=1 \
  -Atc "$versions_sql" -Atc "$runs_sql" > "$backup/before.history"
docker compose -f compose.yaml -f compose.hybrid.yaml up -d --wait postgres
docker compose -f compose.yaml -f compose.hybrid.yaml exec -T postgres \
  psql -X -U wrapeo -d wrapeo -v ON_ERROR_STOP=1 -c 'CREATE EXTENSION IF NOT EXISTS vector'
docker compose -f compose.yaml -f compose.hybrid.yaml exec -T postgres \
  pg_restore -U wrapeo -d wrapeo --no-owner --no-acl --single-transaction < "$backup/database.dump"
docker compose -f compose.yaml -f compose.hybrid.yaml exec -T postgres \
  psql -X -U wrapeo -d wrapeo -v ON_ERROR_STOP=1 \
  -Atc "$versions_sql" -Atc "$runs_sql" > "$backup/after.history"
diff -u "$backup/before.history" "$backup/after.history"
```

PostgreSQL roles are cluster-wide, so a database dump does not contain the Analytics login. The restore also skips source grants and revocations. Before reopening access, have the DBA reapply the source database’s ownership, default privileges, and grants and revocations, including restrictions on `PUBLIC` at the database and schema levels. For example, if the original database revoked `CONNECT` from `PUBLIC`, repeat `REVOKE CONNECT ON DATABASE wrapeo FROM PUBLIC;` and grant `CONNECT` to the required logins. Review object-level grants as well. For Analytics, use the existing dedicated login name and credentials from the configured DSN. Supply its password to `psql` through `WRAPEO_ANALYTICS_DB_PASSWORD` as described in the [company guide](../deploy/company/README.md#add-the-analytics-dashboard).

- Bundled PostgreSQL with the default reader uses `sh ./provision-analytics.sh -f compose.yaml -f compose.hybrid.yaml` from the extracted company directory. For a source checkout, use `sh deploy/company/provision-analytics.sh -f compose.yaml -f compose.hybrid.yaml` from the repository root. The script provisions `wrapeo_analytics` in `public`.
- For managed PostgreSQL or a custom login or schema, have the DBA run `deploy/company/analytics-role.sql` in the restored database with `psql -X -v wrapeo_schema=YOUR_SCHEMA -v wrapeo_reader=YOUR_ROLE -f deploy/company/analytics-role.sql`. In an extracted package the file is `analytics-role.sql`. Use a login dedicated to this installation in that cluster. Restore as the application role or have the DBA arrange the required ownership for Core migrations.

Confirm with the Analytics login that it can read `analytics_procedures_v1`, `analytics_versions_v1`, and `analytics_runs_v1`, and that its effective privileges do not allow reading or writing base tables or creating objects in the Wrapeo schema. Review `PUBLIC` grants and any role memberships if these checks fail. The role script grants database `CONNECT`, schema `USAGE`, and `SELECT` on those three views, and configures the search path and read-only transaction default. Remove the password from your shell once provisioning finishes.

Set the embeddings configuration and run `docker compose -f compose.yaml -f compose.hybrid.yaml up -d --wait` using the same options. Add `--build` for the source stack and append the Analytics overlay if enabled. Core queues existing active versions for indexing. Run an existing credentialed procedure without replacing its credential, and check its result and the restored history in Analytics if enabled. For rollback, stop the hybrid services and bring up the original Compose selection with the original volume and credentials. Writes accepted after cutover live in the hybrid database, so reconcile them before reverting.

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

For server execution with managed PostgreSQL, use the [company external Compose stack](../deploy/company/README.md#use-a-company-managed-postgresql-database) with hybrid and embeddings settings. The standalone Core below serves search and catalog operations. `wrapeo run` requires Runner. Set `WRAPEO_TOKEN`, `WRAPEO_SEARCH_MODE=hybrid`, the model settings, and your TLS-enabled `WRAPEO_DATABASE_URL` in `.env.wrapeo-core`. If the database uses a private CA, mount its certificate in the container and set `sslrootcert` in the DSN.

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

Runner can export `wrapeo.runner.core.last_success.age` in seconds when its environment points to an OTLP collector reachable on the Runner control network. The gauge starts after the first successful authenticated readiness check.

The `wrapeo.run` trace includes the Core submission and result inspection. The journal tracks submission, start, and finish timestamps. The `wrapeo.operation.duration` histogram reports durations by operation. Run `WRAPEO_BENCHMARK=1 go test -count=1 -v ./integration -run '^TestMVPLatency$'` with `WRAPEO_TEST_DATABASE_URL` set to measure search and registration latency locally.

CI bundles the tested Core and Analytics images, the company Compose bundle, and Linux and macOS CLI archives for amd64 and arm64 under the revision SHA. Tagged releases publish the images separately from the company and CLI downloads. Run `./scripts/build-cli.sh ./dist REVISION` to build CLI archives locally.
