# Wrapeo codebase guide

The repository builds two Go binaries. `wrapeo-core` serves the HTTP API and stores the procedure catalog and run history in PostgreSQL. `wrapeo` is the client that calls that API and runs procedures in a child Node.js process on the client machine. [Agent quick start](../README.md#quick-start) · [Architecture diagram](diagrams/wrapeo-overview.drawio)

The applications live in `packages/`. CLI and Core share the root Go module, and their private packages live under their own `internal` directories. The root `internal/` holds procedure and run types, validation, and telemetry used by both binaries. `packages/analytics` has its own Node.js dependencies and build. [`packages/site`](../packages/site) is reserved for the landing page.

The optional [Analytics app](../packages/analytics) builds separately with TanStack Start and Node.js 26. It follows Feature-Sliced Design. `packages/analytics/src/app` wires file routes, loaders, and server functions. `pages` holds route UI and `widgets/run-table` holds the run table used by multiple pages. `features/admin-session` owns sign-in and sessions, `entities/catalog` owns procedures, versions, and runs, and `shared` holds reusable UI and helpers. Use slice entry points for cross-layer imports and keep database and credential access in server-only modules. Core owns the [versioned SQL views](../packages/core/internal/postgres/migrations/005_analytics_views.sql) that Analytics reads. [Company packages](distribution.md)

## Where to start

- [packages/cli/main.go](../packages/cli/main.go) parses CLI arguments and dispatches commands. For execution, follow `executeRun` in [packages/cli/runs.go](../packages/cli/runs.go). The shared HTTP client lives in [packages/cli/client.go](../packages/cli/client.go).
- [packages/core/main.go](../packages/core/main.go) loads settings, applies migrations, selects the search mode, and starts the HTTP server. [http.go](../packages/core/http.go) registers routes and their required permissions. [auth.go](../packages/core/auth.go) authenticates credentials and manages agent tokens. [runs.go](../packages/core/runs.go) handles registration and completion. [history.go](../packages/core/history.go) lists runs.
- [internal/procedure](../internal/procedure) handles package and JSON Schema validation, canonical JSON, and content digests. [internal/runlog](../internal/runlog) defines run requests, statuses, records, and matching rules for retries.
- [Core storage](../packages/core/internal/postgres) owns SQL, migrations, and storage operations. [Core catalog](../packages/core/internal/catalog) coordinates hybrid search and background indexing. [Embeddings client](../packages/core/internal/embedding) reads model settings and calls the embeddings API.
- [packages/cli/internal/runner/runner.go](../packages/cli/internal/runner/runner.go) prepares files and environment variables and starts Node.js. The embedded [runner.mjs](../packages/cli/internal/runner/runner.mjs) loads `main.mjs`, calls `run(input)`, and writes the result to a temporary file. [internal/telemetry](../internal/telemetry) connects CLI and Core traces and handles optional OTLP export.

[OpenAPI](../api/openapi.yaml) defines the external contract. The [integration tests](../integration) build both binaries and exercise their public interfaces against PostgreSQL.

## Follow a request

### CLI authentication

`wrapeo auth login` sends the supplied token to `GET /v1/auth/whoami` before saving a connection profile. The CLI keeps interactive tokens in the OS keychain and uses the injected environment value in sandboxes. Core matches the request's route to its required scope and checks agent token expiry and revocation against PostgreSQL. A verified token ID scopes run registration, history and results in storage. Analytics issues and revokes tokens through a separate Core credential, while its database login only reads reporting views. [CLI authentication](../packages/cli/auth.go) · [Core authorization](../packages/core/auth.go) · [Token management](../packages/analytics/src/features/manage-agent-tokens)

### Publication and activation

`wrapeo publish DIR` reads the two package files, validates them, and sends `POST /v1/procedures/{slug}/versions`. Core validates the package again before storing it. [store.go](../packages/core/internal/postgres/store.go) creates a procedure and sets its first active version in one transaction. [versions.go](../packages/core/internal/postgres/versions.go) checks that a candidate's parent belongs to the same procedure. Republishing the same package for the same parent returns the existing version.

Versions are immutable. The digest covers the canonical manifest and the exact JavaScript source bytes. Reformatting the JSON alone preserves the digest. Before writing a downloaded package, the CLI verifies its slug, version UUID, and digest. Activation changes the active pointer and checks the expected UUID in the same SQL statement. A stale expected version returns HTTP `409`. [Package validation](../internal/procedure/package.go) · [Version storage](../packages/core/internal/postgres/versions.go)

### Local execution

1. The CLI downloads the active version or an explicitly requested version and pins its `version_id` for the run.
2. The CLI generates a `run_id` and sends `POST /v1/runs`. Core validates the input against the pinned version's schema and saves a `running` record. The CLI waits for that acknowledgement before starting Node.js.
3. The runner gives Node.js the JSON input and the declared environment variables. Node.js calls `run(input)` within the configured execution budget. The CLI checks output size and schema, and Core validates successful output before recording it.
4. The CLI sends the result to `PUT /v1/runs/{id}/result`. A network retry keeps the original run ID and request body. An identical delivery returns the existing record. Different content for that ID returns `409`. Retries only deliver HTTP requests.
5. Core presents unfinished runs past their deadline as `unknown`. The SQL read query derives this status. An unfinished record can still accept a late result. Once the executor has delivered a terminal outcome, the ordinary retry rules apply.

History includes every version of a procedure. Agent requests are filtered to records registered by that token and covered by its version grants where protection is enabled. Results sort by `started_at` and then `run_id`, both descending. The cursor includes both values, so equal timestamps remain pageable. `runs` returns summaries, while `inspect` returns the complete input and output. [CLI execution](../packages/cli/runs.go) · [Run storage](../packages/core/internal/postgres/runs.go) · [Cursor pagination](../packages/core/internal/postgres/history.go)

### Search and indexing

`wrapeo find QUERY` calls `GET /v1/procedures?q=...`. The default mode ranks active versions using their slugs and description text in PostgreSQL. In hybrid mode, Core can get a query embedding and merge lexical and vector results by their positions in the two ranked lists. An exact slug, missing ready vectors, or a provider failure routes to lexical search.

The hybrid worker leases jobs for unprotected active versions with missing vectors. It holds a per-procedure advisory lock during the model request so protection can take effect without a concurrent send. The claim transaction stays separate, and the worker updates the job only if it still owns the attempt and the version remains active and unprotected. Publication and activation continue while the model is unavailable. [Search and rank fusion](../packages/core/internal/catalog/hybrid.go) · [Indexing worker](../packages/core/internal/catalog/worker.go)

### Core HTTP execution

The CLI submits `executor_kind: core-http` for `core-http-v1` manifests. Core verifies the runtime, agent grant and protected state before registering a run. The server-only adapter resolves the operator's version binding, reads the credential at dispatch, and returns validated output fields. Only Core writes the result. Analytics uses the same run views for both execution kinds. [Core run handlers](../packages/core/runs.go) · [Connection adapter](../packages/core/internal/connections/connections.go)

## Data and startup

- `procedures` stores the slug, active version pointer and protection flag.
- `procedure_versions` stores the package, digest, and optional parent version.
- `runs` pins each input, result, deadline, and status to a concrete `version_id` and records the issuing agent token ID for agent runs.
- `agent_tokens` stores the token hash, scopes, expiration and revocation timestamps.
- `procedure_access_grants` grants protected version access to a specific agent token ID.
- `procedure_embeddings` stores derived vectors and job state by model profile and version in hybrid mode.

Core applies the [base migrations](../packages/core/internal/postgres/migrations) before opening the HTTP port. It applies the [hybrid migration](../packages/core/internal/postgres/hybrid) separately after checking that `vector` is available. Add a new migration for a schema change so existing installations receive it at startup.

The HTTP server runs in a goroutine. A `select` waits for the server to exit or the process context to be canceled. On shutdown, Core gives active HTTP requests up to five seconds to finish. In hybrid mode, Core also cancels the worker and waits for it before closing the PostgreSQL pool. [Core startup and shutdown](../packages/core/main.go)

## Build and test

Run these commands from the repository root with Go 1.27.1. Use `make cli core` to write both binaries to `bin/`. Use `make analytics-up` to start the integrated local stack. [Local setup](operations.md#run-core-locally)

```sh
go build ./...
go test ./...
```

Integration tests need Node.js 26 and a disposable PostgreSQL database. This example starts PostgreSQL with an automatically assigned local port.

```sh
test_db="$(docker run --rm -d -p 127.0.0.1::5432 \
  -e POSTGRES_USER=wrapeo -e POSTGRES_PASSWORD=wrapeo-test -e POSTGRES_DB=wrapeo \
  postgres:17-alpine)"
until docker exec "$test_db" pg_isready -h 127.0.0.1 -U wrapeo -d wrapeo; do sleep 1; done
export WRAPEO_TEST_DATABASE_URL="postgres://wrapeo:wrapeo-test@$(docker port "$test_db" 5432/tcp)/wrapeo?sslmode=disable"
export WRAPEO_TEST_NODE26="$(command -v node)"
GOFLAGS=-race GORACE=atexit_sleep_ms=0 go test -race -count=1 -v ./...
docker stop "$test_db"
unset WRAPEO_TEST_DATABASE_URL WRAPEO_TEST_NODE26
```

Tests create separate schemas in the test database. Set `WRAPEO_TEST_HYBRID_DATABASE_URL` to a disposable PostgreSQL database with `vector` installed in `public` to include hybrid tests. CI uses an HTTP stub for embeddings. [CI workflow](../.github/workflows/search.yml) · [Real-model benchmark](operations.md#measure-search-quality)

For an HTTP or CLI change, exercise the affected flow and update [OpenAPI](../api/openapi.yaml). The integration tests cover [publication and export](../integration/stage1_test.go), [search](../integration/stage2_test.go), [execution](../integration/stage3_test.go), [retry behavior](../integration/stage4_test.go), and [versioning and history](../integration/stage5_test.go). CI also runs a [smoke test against a fresh Compose installation](../scripts/smoke.py).

From `packages/analytics/`, use Node.js 26 and run the local checks.

```sh
npm ci --ignore-scripts
npm run check
npm run test:coverage
npm run build
```

Biome checks formatting and lint rules. Run `npm run lint` for lint only or `npm run format` to write formatting changes. `npm test` runs Vitest. CI requires at least 80% coverage for lines, statements, functions, and branches. Tailwind utilities live with the UI that uses them.

To start Analytics locally, provision a reader role with the [company setup SQL](../deploy/company/analytics-role.sql), create the verifier file with `node scripts/hash-password.mjs USERNAME` and a password on stdin, and set `WRAPEO_ANALYTICS_DATABASE_URL`, `WRAPEO_ANALYTICS_ADMINS_FILE`, and `WRAPEO_ANALYTICS_ORIGIN`. Use `http://127.0.0.1:3000` for a local origin. Run `npm start` to serve the production bundle. CI signs in to the packaged app and reads real CLI run records. [Analytics smoke test](../scripts/smoke-analytics.py) · [Deployment instructions](../deploy/company/README.md#add-the-analytics-dashboard)
