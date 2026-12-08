# Install Wrapeo Core

Download `wrapeo-company-VERSION.tar.gz` and `SHA256SUMS` for your version. The company package contains the Compose files and image references for Core, Runner, and Analytics. Run the commands from the extracted directory on a machine with Docker Compose. [Wrapeo releases](https://github.com/funsionx/wrapeo/releases)

Verify the archive against `SHA256SUMS`. If the images are private, authenticate with `docker login ghcr.io` using a classic personal access token with `read:packages` and access to the packages. GitHub makes new GHCR packages private on their first publication. For a public release, the maintainer makes the Core, Runner, and Analytics packages public in their package settings. [GitHub Container Registry](https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-container-registry)

Run the initializer with `openssl` available. On a fresh installation it creates `.env` and initializes Runner credentials inside `.secrets`. It keeps existing files. Use the [upgrade instructions](#upgrade) for an existing installation. For a source checkout, set `WRAPEO_CORE_IMAGE` as described below before starting Compose.

```sh
sh init-env.sh
docker compose -f compose.yaml up -d --wait
```

Core listens on `127.0.0.1:8080` on the host. Use a reverse proxy for HTTPS. The generated `WRAPEO_TOKEN` provides installation-wide API access for operators. For routine agent access, [enable agent tokens](#enable-agent-tokens) and give each sandbox a separate credential. PostgreSQL listens within the Compose network and stores data on a persistent volume.

## Runner and procedure isolation

Runner starts with the base Compose stack on Linux Docker or Docker Desktop in Linux container mode. Its image packages Node.js and the gVisor runtime. Each run uses a separate rootless gVisor sandbox with a read-only runtime and procedure, a bounded temporary workspace, and brokered networking through Core. Docker applies CPU, memory, process, and temporary filesystem limits to the Runner service. Scale Runner replicas for additional capacity. Runner reports ready after both a sandbox check and a successful authenticated check of Core and its PostgreSQL connection. An explicitly failed Core check or a last success at least 15 seconds old makes Runner unready. Runner’s liveness endpoint remains available during a Core outage. Before launching a sandbox, Runner waits for Core to confirm the attempt’s execution deadline and lease. A lost confirmation can be retried with the same attempt ID while its claim remains valid.

`init-env.sh` initializes the worker token and the procedure encryption key under `.secrets`. Back up the key separately from PostgreSQL and preserve it across upgrades. The worker token goes to Core and Runner. The encryption key goes to Core. Set `WRAPEO_RUNNER_DENY_HOSTS` to your public Core and Analytics hostnames and any other endpoints that procedures must never call.

Runner uses Docker's default seccomp profile with additional calls for gVisor's rootless namespaces and mounts. The modified profile and its Apache 2.0 license ship with Compose. [Docker profile source](https://github.com/moby/profiles/blob/main/seccomp/default.json) · [gVisor on Docker Desktop](https://gvisor.dev/blog/2024/09/23/safe-ride-into-the-dangerzone/)

## Build the company images locally

From the repository root, build the images and then switch to the deployment directory.

```sh
docker build -f packages/core/Dockerfile -t wrapeo-core:local .
docker build -f packages/runner/Dockerfile -t wrapeo-runner:local .
docker build -t wrapeo-analytics:local packages/analytics
cd deploy/company
```

For a fresh checkout, run `sh init-env.sh` from this directory. Before starting Compose, set `WRAPEO_CORE_IMAGE=wrapeo-core:local` and `WRAPEO_RUNNER_IMAGE=wrapeo-runner:local`. For Analytics, set `WRAPEO_ANALYTICS_IMAGE=wrapeo-analytics:local`.

## Add the Analytics dashboard

Analytics lets administrators inspect procedure source and manifests, version history, and run inputs, outputs, and errors. Use a private HTTPS address and set `WRAPEO_ANALYTICS_ORIGIN` to its exact origin, for example `https://analytics.example.com`. Route it to `127.0.0.1:3000` on the host. Loopback HTTP origins are available for local testing.

With bundled PostgreSQL, start Core first so it can create the SQL views. Create a separate database password and add it to `WRAPEO_ANALYTICS_DATABASE_URL` in `.env`. The command below grants the login access to the reporting views. For a hybrid installation, use `-f compose.yaml -f compose.hybrid.yaml` for starting Core, provisioning the database login, and starting Analytics. From `deploy/company` in a source checkout, use `-f compose.yaml -f ../../compose.hybrid.yaml` instead. When starting Analytics, append `-f compose.analytics.yaml` to the hybrid file selection.

```sh
docker compose up -d --wait core
export WRAPEO_ANALYTICS_DB_PASSWORD="$(openssl rand -hex 32)"
sh provision-analytics.sh
printf '\nWRAPEO_ANALYTICS_DATABASE_URL=postgres://wrapeo_analytics:%s@postgres:5432/wrapeo?sslmode=disable\n' \
  "$WRAPEO_ANALYTICS_DB_PASSWORD" >> .env
unset WRAPEO_ANALYTICS_DB_PASSWORD
```

Create an admin username and a password of at least 16 bytes. Run this in Bash. The hidden input is sent to the verifier generator on stdin. The host directory is private and the verifier file is readable by the container's unprivileged user.

```bash
install -d -m 0700 .secrets
analytics_image=$(sed -n 's/^WRAPEO_ANALYTICS_IMAGE=//p' .env)
read -r -s -p 'Analytics admin password: ' analytics_password
printf '\n'
printf '%s' "$analytics_password" | docker run --rm -i --entrypoint node \
  "$analytics_image" /app/scripts/hash-password.mjs admin > .secrets/analytics-admins.json
unset analytics_password
chmod 0444 .secrets/analytics-admins.json
docker compose -f compose.yaml -f compose.analytics.yaml up -d --wait
```

Open the Analytics URL and sign in. The file contains salted scrypt password verifiers. For additional administrators, generate one file per username and merge the entries into the same JSON object. To rotate a password or remove an account, replace the verifier file and recreate the Analytics container. Run a single Analytics replica. Its sessions live in memory and a restart signs everyone out.

### Enable candidate publication

Analytics starts with viewing access. To enable **Edit source**, set `WRAPEO_ANALYTICS_CORE_URL=http://core:8080` for the private Compose connection and set `WRAPEO_ANALYTICS_PUBLISHERS` to the comma-separated usernames allowed to publish. Create a separate `WRAPEO_CANDIDATE_TOKEN` in `.env`, for example with `printf '\nWRAPEO_CANDIDATE_TOKEN=%s\n' "$(openssl rand -hex 32)" >> .env`. Restart using the same Compose files. Core accepts this token only for publishing a source edit as a candidate. Its existing manifest, active version, and run history stay intact. The browser uses its Analytics session, and Analytics keeps its read-only PostgreSQL role.

### Enable agent tokens

Set `WRAPEO_ANALYTICS_CORE_URL=http://core:8080` for the private Compose connection and set `WRAPEO_ANALYTICS_TOKEN_ADMINS=admin` or a comma-separated list of the Analytics usernames that can issue and revoke tokens. Generate the dedicated server credential once and recreate Core and Analytics with the same Compose files.

```sh
printf '\nWRAPEO_AGENT_ADMIN_TOKEN=%s\n' "$(openssl rand -hex 32)" >> .env
docker compose -f compose.yaml -f compose.analytics.yaml up -d --wait
```

Core and the Analytics server share this credential for token and procedure access management. Signing into Analytics uses the administrator's own username and password. From **Agent tokens**, issue separate credentials for individual sandboxes, assign only the permissions they need, and share the displayed values through sandbox secrets. From a procedure's detail page, enable protection and grant an agent access to the version it should use. PostgreSQL stores a hash and metadata for each token. Revoke a lost token in Analytics and issue a replacement. [CLI authentication and permissions](https://github.com/funsionx/wrapeo/blob/main/docs/operations.md#authenticate-the-cli)

### Set up procedure credentials

In Analytics, review the operation declared by a credential-bearing procedure version, approve it, and grant the agent token access to the version. On the agent token's row, create a credential setup link and give it to the person who owns the provider token. They can open that link and add or rotate the value for any approved procedure the agent token can run. [Worked example](https://github.com/funsionx/wrapeo/tree/main/examples/account-summary)

## Use a company-managed PostgreSQL database

Provision a dedicated database or schema and a Core role that can apply migrations there. Set the TLS-enabled connection string in `WRAPEO_DATABASE_URL` and start Core with the external configuration.

```sh
docker compose -f compose.external.yaml up -d --wait
```

For Analytics on managed PostgreSQL, have a DBA run `analytics-role.sql` in the Wrapeo database after Core starts. Supply `WRAPEO_ANALYTICS_DB_PASSWORD` in the `psql` environment. Pass the schema with `-v wrapeo_schema=YOUR_SCHEMA` and use `-v wrapeo_reader=YOUR_ROLE` for a dedicated login unique to this installation in the cluster. Set `WRAPEO_ANALYTICS_DATABASE_URL` to the new role's TLS-enabled DSN and follow the admin verifier setup. Start both services with `docker compose -f compose.external.yaml -f compose.analytics.yaml up -d --wait`.

## Add hybrid search

For a fresh bundled database, first run `sh init-env.sh`. Then set `WRAPEO_SEARCH_MODE=hybrid` and the embeddings provider settings in `.env`. Initialize `vector` in the database before starting Core and Runner.

```sh
docker compose -f compose.yaml -f compose.hybrid.yaml up -d --wait postgres
docker compose -f compose.yaml -f compose.hybrid.yaml exec -T postgres \
  psql -X -U wrapeo -d wrapeo -v ON_ERROR_STOP=1 -c 'CREATE EXTENSION IF NOT EXISTS vector'
docker compose -f compose.yaml -f compose.hybrid.yaml up -d --wait
```

From a source checkout, use `-f ../../compose.hybrid.yaml` for the override when working in `deploy/company`.

An existing standard PostgreSQL installation requires a backup and a restore into the hybrid volume. Follow the [migration guide](https://github.com/funsionx/wrapeo/blob/main/docs/operations.md#migrate-an-existing-compose-installation) before switching. With managed PostgreSQL, have the DBA install `vector` in the database and use the external configuration with the hybrid and provider settings.

## Upgrade

Keep the original bundle, Compose project name, file selection, `.env`, and secret files for rollback. Drain active runs and pause writes before taking the pre-upgrade PostgreSQL backup. Back up `.env`, the worker token, the procedure encryption key, and the Analytics admin verifier if enabled, using private storage. Keep the existing database volume for bundled PostgreSQL, or the same DSN for managed PostgreSQL. Record a successful run of a procedure that uses a stored credential and an existing run you can locate in Analytics.

From the old installation directory, run `docker compose config --format json` with the same project, environment files, and `-f` options used to launch it. Inspect only the resolved project name, volume names, and credential paths. This example includes the Analytics overlay. Omit it if Analytics is disabled, substitute `compose.external.yaml` for managed PostgreSQL, and keep the hybrid overlay in the same position if used.

```sh
docker compose -f compose.yaml -f compose.analytics.yaml config --format json | jq '{
  project: .name,
  database_volume: .volumes["postgres-data"].name,
  hybrid_volume: .volumes["hybrid-postgres-data"].name,
  runner_token: .secrets["runner-token"].file,
  procedure_key: .secrets["procedure-key"].file,
  analytics_admins: (first(.services.analytics.volumes[]? | select(.target == "/run/wrapeo/analytics-admins.json").source) // null)
}'
```

In the separate extracted release directory, skip initialization. Copy the existing `.env` with `install -m 0600 /absolute/path/to/old/.env .env`. Keep any other environment files and custom overlays in the Compose invocation. In the new `.env`, replace or add `WRAPEO_RUNNER_TOKEN_PATH` and `WRAPEO_SECRET_KEY_PATH` with the absolute paths reported by the old configuration. For Analytics also set `WRAPEO_ANALYTICS_ADMINS_FILE` to the reported absolute path. Use the existing files in place, keeping their permissions and the private parent directory intact. If moving the files to permanent storage, copy them with `cp -p` under a directory with mode `0700`, verify each file with `cmp -s`, and point the variables at the copies. All mounted files must remain readable by the corresponding container user. An absent encryption key requires recovery from backup.

Replace the `WRAPEO_CORE_IMAGE`, `WRAPEO_RUNNER_IMAGE`, and enabled `WRAPEO_ANALYTICS_IMAGE` entries in the copied `.env` with the matching entries from the new archive's `release-images.env`. Unset stale shell overrides for these image and credential-path variables, or update those overrides wherever they are set. Keep other settings. Run `docker compose` with the same `-p PROJECT` and corresponding new release Compose files. Before starting, compare the effective project, volume, and mount paths with the old configuration and check `docker compose config --images` for the expected release references. Pull the images and run `docker compose up -d --wait` using those same options. Core applies migrations at startup. For a rolling update, upgrade Core before Runner so the new Runner can authenticate its readiness checks.

After Core and Runner pass readiness checks, run the same credentialed procedure without re-entering the credential. Sign in to Analytics if enabled and verify both the new run and the existing run history. Resume normal traffic after these checks. If rollback is needed, stop the new services and use the original bundle, paths, and images with the same project. After a schema change, restore the pre-upgrade backup into a clean database before starting the older release. Keep both database volumes and backups until verification is complete.

When upgrading to the first Analytics-compatible release on a large database, a DBA can build the run-history index before restarting Core. In the Wrapeo schema, run `CREATE INDEX CONCURRENTLY runs_started_at ON runs (started_at DESC, id DESC);` and confirm the index is valid. If the build leaves an invalid index, use `DROP INDEX CONCURRENTLY runs_started_at;` and retry.

### Upgrade from client execution

Keep the existing Compose project, environment file, and database volume. Update the Core and Runner image references. For an installation that has never used Runner or stored procedure credentials, create the initial files with `sh init-runner.sh .secrets` from the directory that Compose uses for its credential paths. Update the CLI after Core and Runner pass readiness checks. Drain active client-side jobs before upgrading. Existing package exports, grants, and journal entries remain available. A compatible CLI and Core can temporarily enable `WRAPEO_LEGACY_EXECUTION=1` for ordinary local Node versions during a coordinated rollback. A version with credential operations requires server execution.

Replace old `required_env` manifests or `core-http-v1` connection versions with new Node candidates using approved operations. Approve and grant the new version, enter the new credential in Analytics, and verify a run before revoking the old provider credential and removing its mounted files.
