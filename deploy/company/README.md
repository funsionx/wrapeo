# Install Wrapeo Core

Download `wrapeo-company-VERSION.tar.gz` and `SHA256SUMS` for your version. The company package contains the Compose files and image references for Core and Analytics. Run the commands from the extracted directory on a machine with Docker Compose. [Wrapeo releases](https://github.com/funsionx/wrapeo/releases)

Verify the archive against `SHA256SUMS`. If the images are private, authenticate with `docker login ghcr.io` using a classic personal access token with `read:packages` and access to the packages. GitHub makes new GHCR packages private on their first publication. For a public release, the maintainer makes both the Core and Analytics packages public in their package settings. [GitHub Container Registry](https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-container-registry)

Run the initializer with `openssl` available. It keeps existing `.env` files and writes new credentials directly to a private file. For a source checkout, set `WRAPEO_CORE_IMAGE` as described below before starting Compose.

```sh
sh init-env.sh
docker compose up -d --wait
```

Core listens on `127.0.0.1:8080` on the host. Use a reverse proxy for HTTPS. The generated `WRAPEO_TOKEN` provides installation-wide API access for operators. For routine agent access, [enable agent tokens](#enable-agent-tokens) and give each sandbox a separate credential. PostgreSQL listens within the Compose network and stores data on a persistent volume.

## Build the company images locally

From the repository root, build the images and then switch to the deployment directory.

```sh
docker build -f packages/core/Dockerfile -t wrapeo-core:local .
docker build -t wrapeo-analytics:local packages/analytics
cd deploy/company
```

For a fresh checkout, follow the setup above using `.env.example` from this directory. Set `WRAPEO_CORE_IMAGE=wrapeo-core:local` and, for Analytics, `WRAPEO_ANALYTICS_IMAGE=wrapeo-analytics:local`.

## Add the Analytics dashboard

Analytics lets administrators inspect procedure source and manifests, version history, and run inputs, outputs, and errors. Use a private HTTPS address and set `WRAPEO_ANALYTICS_ORIGIN` to its exact origin, for example `https://analytics.example.com`. Route it to `127.0.0.1:3000` on the host. Loopback HTTP origins are available for local testing.

With bundled PostgreSQL, start Core first so it can create the SQL views. Create a separate database password and add it to `WRAPEO_ANALYTICS_DATABASE_URL` in `.env`. The command below grants the login access to the reporting views. Pass `-f compose.yaml -f compose.hybrid.yaml` to the provision script if you use the bundled hybrid configuration.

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

### Configure a procedure connection

Run Core on a host the agent cannot administer. Give Core read access to a private directory outside the repository. Set `WRAPEO_CONNECTIONS_DIR` to this host directory in `.env`. With the supplied image, account `65532:65532` needs access to the mounted files. Use the same Compose files and project name for subsequent restarts.

Create a one-line bearer token file such as `billing.token` in that directory using your server secret manager or administrator. Keep the token out of the manifest, the CLI input and the agent's environment. Create `connections.json` in the same directory with one entry per approved version. Replace the sample UUID and URL. In this example the provider endpoint accepts `month` and returns a top-level integer field named `count`.

```json
[
  {
    "name": "billing",
    "version_id": "00000000-0000-0000-0000-000000000001",
    "url": "https://billing.example.com/api/invoice-count",
    "token_file": "/run/wrapeo-connections/billing.token",
    "query": ["month"],
    "output": ["count"]
  }
]
```

Restart Core with the connection overlay. Include `-f compose.analytics.yaml` if you use Analytics. From a source checkout and the repository root, use `-f deploy/company/compose.connections.yaml` for the overlay.

```sh
docker compose -f compose.yaml -f compose.connections.yaml up -d --wait core
```

Core loads the connection mapping at startup and reads each token file on demand. Replace the token file atomically to rotate a credential for the same account. To change the account or destination, configure a new procedure version and grant it explicitly. Use an HTTPS endpoint under operator control and choose output fields the agent may see. The pilot allows plain HTTP on literal loopback for local testing. Core keeps provider bodies, redirects and errors out of the agent response except for the configured fields. The provider endpoint receives the bearer token for authentication.

## Use a company-managed PostgreSQL database

Provision a dedicated database or schema and a Core role that can apply migrations there. Set the TLS-enabled connection string in `WRAPEO_DATABASE_URL` and start Core with the external configuration.

```sh
docker compose -f compose.external.yaml up -d --wait
```

For Analytics on managed PostgreSQL, have a DBA run `analytics-role.sql` in the Wrapeo database after Core starts. Supply `WRAPEO_ANALYTICS_DB_PASSWORD` in the `psql` environment. Pass the schema with `-v wrapeo_schema=YOUR_SCHEMA` and use `-v wrapeo_reader=YOUR_ROLE` for a dedicated login unique to this installation in the cluster. Set `WRAPEO_ANALYTICS_DATABASE_URL` to the new role's TLS-enabled DSN and follow the admin verifier setup. Start both services with `docker compose -f compose.external.yaml -f compose.analytics.yaml up -d --wait`.

## Add hybrid search

For a fresh bundled database, use the hybrid override and set `WRAPEO_SEARCH_MODE=hybrid` and the embeddings provider settings in `.env`. Initialize `vector` in the database before starting Core.

```sh
docker compose -f compose.yaml -f compose.hybrid.yaml up -d --wait postgres
docker compose -f compose.yaml -f compose.hybrid.yaml exec -T postgres \
  psql -U wrapeo -d wrapeo -v ON_ERROR_STOP=1 -c 'CREATE EXTENSION IF NOT EXISTS vector'
docker compose -f compose.yaml -f compose.hybrid.yaml up -d --wait
```

From a source checkout, use `-f ../../compose.hybrid.yaml` for the override when working in `deploy/company`.

An existing standard PostgreSQL installation requires a backup and a restore into the hybrid volume. Follow the [migration guide](https://github.com/funsionx/wrapeo/blob/main/docs/operations.md#migrate-an-existing-compose-installation) before switching. With managed PostgreSQL, have the DBA install `vector` in the database and use the external configuration with the hybrid and provider settings.

## Upgrade

Back up PostgreSQL and save the current `.env`. Use the new release's bundle, copy the current settings into its `.env`, and set `WRAPEO_CORE_IMAGE` to the new release's image reference. Start it with the same Compose files and project name. The default project name is `wrapeo`. Core applies migrations at startup. Check a known procedure and its run history after the upgrade. For recovery after a schema change, restore the pre-upgrade backup before using the older release.

When upgrading to the first Analytics-compatible release on a large database, a DBA can build the run-history index before restarting Core. In the Wrapeo schema, run `CREATE INDEX CONCURRENTLY runs_started_at ON runs (started_at DESC, id DESC);` and confirm the index is valid. If the build leaves an invalid index, use `DROP INDEX CONCURRENTLY runs_started_at;` and retry. If Analytics is enabled, update `WRAPEO_ANALYTICS_IMAGE` to the matching release as well.
