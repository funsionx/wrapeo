# Wrapeo package split plan

Wrapeo will ship four independently installable packages from this repository. A user installs the CLI in the machine or agent sandbox where procedures run. A company deploys Core with PostgreSQL and can add Analytics to the same installation. Site is a public landing page with its own deployment.

## Package boundaries

- **CLI** ships `wrapeo` as a standalone archive for Linux and macOS on amd64 and arm64. It owns commands, HTTP client behavior, and local procedure execution. It connects to Core through the existing [HTTP API](../api/openapi.yaml) with `WRAPEO_URL` and `WRAPEO_TOKEN`. Node.js 26 is required for `run`. Preserve the current commands, exit codes, and JSON output.
- **Core** ships the `wrapeo-core` container image. It owns the catalog, procedure versions, run history, and database migrations. The default installation uses standard PostgreSQL and lexical search. Hybrid search adds pgvector and an embeddings provider by configuration. OTLP export is opt-in.
- **Analytics** ships a separate TanStack Start container image with an admin dashboard. It reads Wrapeo data in the company's PostgreSQL through a versioned SQL interface owned by Core. Admins sign in with individually provisioned credentials and can inspect procedures, versions, and runs, including saved payloads and source. Both bundled and externally managed PostgreSQL can supply the data. Core startup and CLI operations are independent of Analytics availability.
- **Site** ships as a standalone static site service. It explains Wrapeo and links to verified release downloads and installation docs. It deploys independently and uses public release information as its sole data source.

The applications live in [packages/](../packages). [CLI](../packages/cli) and [Core](../packages/core) build separate artifacts and share the root Go module. Shared procedure, run, and telemetry code lives in [internal/](../internal). [Analytics](../packages/analytics) builds from its own Node.js package, and [Site](../packages/site) has a directory reserved for its separate deployment.

## Company installation

The release bundle includes the [company Compose files](../deploy/company), an environment template, and installation instructions. The root [Compose](../compose.yaml) and [Makefile](../Makefile) serve the source-based local demo, including optional Analytics.

- `compose.yaml` starts Core and bundled PostgreSQL with a persistent volume. PostgreSQL stays on the internal network. The company exposes Core over HTTPS for its CLI users.
- The optional `compose.analytics.yaml` adds Analytics to the base stack. Use `docker compose -f compose.yaml -f compose.analytics.yaml up -d --wait` for the three-service installation. Analytics waits for the Core schema to be ready and uses its own read-only database credentials. The dashboard stays behind company access control.
- `compose.external.yaml` provides the Core service for an existing company PostgreSQL deployment and works with the same Analytics overlay. Configure `WRAPEO_DATABASE_URL` for Core and a separate read-only DSN for Analytics against the same Wrapeo database. The DBA provisions and grants access to the roles. This installation starts only Core and the optional Analytics service.
- Keep hybrid search as an independent option. For either database arrangement, Analytics uses the same read interface in lexical and hybrid modes. Document how to migrate an existing volume to pgvector before enabling hybrid search. Adding or removing Analytics alone must retain the current volume. See the [existing database migration guidance](operations.md#migrate-an-existing-compose-installation).

## Analytics data contract

Expose versioned SQL views through a Core migration. The views cover the catalog and active version pointers, version metadata and ancestry, manifests and JavaScript source, and run metadata and payloads. Grant the Analytics role `SELECT` on those views only. Provision the role during Analytics setup using the same permissions model for bundled and managed PostgreSQL.

Use the saved `version_id` to attribute each run to the version that executed. Preserve the existing [run status behavior](development.md#local-execution). An unfinished run past its deadline appears as `unknown`, and a late result can update the status shown in later queries. Put that status rule in one SQL definition when introducing the read interface so Core history and Analytics agree.

The overview shows catalog totals and recent activity. Run history can be filtered by UTC date range, status, procedure slug, or version ID. Queries use bounded pages and timeouts. Analytics can work with OTLP disabled because the run journal is its source.

## Implementation sequence

1. **Ship CLI and Core separately.** Extend the [CLI archive script](../scripts/build-cli.sh) and [CI workflow](../.github/workflows/search.yml) to publish checked CLI archives, a tagged Core image, and the company deployment bundle. The first release can use matching CLI and Core versions. Test the downloaded CLI from a clean sandbox against the released Core image, then upgrade Core with data in the existing volume and check that version IDs and run history persist.
2. **Define the SQL interface.** Add the versioned view with an additive migration and document the role grants. Test upgrades against populated databases, existing runs across multiple versions, the `unknown` to late-result transition, and access failures when the Analytics role tries to read source tables or write data.
3. **Ship Analytics and the joint Compose installation.** Build the dashboard against the versioned interface and add the optional overlay. Smoke-test the base stack, the three-service stack, and the external-database stack with Analytics enabled. Verify dashboard counts against real CLI runs, confirm the base installation works with standard PostgreSQL and telemetry unset, and restart Core with Analytics stopped. Run the same reporting checks against hybrid mode. Start with an Analytics image compatible with the same release's Core schema and document compatibility as versions diverge.
4. **Ship Site independently.** Deploy the landing page as a separate static service. Link to release archives, checksums, and both company installation options. Check links and build the site without company credentials or a running Core.
