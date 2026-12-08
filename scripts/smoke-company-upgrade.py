"""Upgrade an installed company bundle, then migrate its database to hybrid search."""

import argparse
import json
import os
from pathlib import Path
import secrets
import subprocess
import tempfile
from urllib.request import Request, urlopen


def run(*args, **kwargs):
    return subprocess.check_output(args, timeout=180, **kwargs)


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def provider_overlay(path, image, token):
    host = "provider.wrapeo.test"
    key = path / "provider.key"
    cert = path / "provider.crt"
    run("openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1",
        "-subj", f"/CN={host}", "-addext", f"subjectAltName=DNS:{host}",
        "-keyout", key, "-out", cert, stderr=subprocess.DEVNULL)
    key.chmod(0o444)
    server = """
const fs = require('node:fs');
require('node:https').createServer({
  key: fs.readFileSync('/provider.key'), cert: fs.readFileSync('/provider.crt')
}, (req, res) => {
  if (req.url === '/v1/embeddings') {
    req.resume();
    return res.end(JSON.stringify({data: [{embedding: [1, 0]}]}));
  }
  if (req.headers.authorization !== 'Bearer ' + process.env.TEST_PROVIDER_TOKEN) {
    res.statusCode = 401;
    return res.end();
  }
  res.end(JSON.stringify({count: 42}));
}).listen(443, '0.0.0.0');
"""
    overlay = path / "provider.json"
    overlay.write_text(json.dumps({
        "services": {
            "core": {
                "networks": ["default", "runner-control", "test-provider"],
                "environment": {"SSL_CERT_FILE": "/provider.crt"},
                "volumes": [f"{cert}:/provider.crt:ro"],
                "depends_on": {"provider": {"condition": "service_healthy"}},
            },
            "provider": {
                "image": image,
                "command": ["node", "-e", server],
                "environment": {"TEST_PROVIDER_TOKEN": token},
                "volumes": [f"{cert}:/provider.crt:ro", f"{key}:/provider.key:ro"],
                "networks": {"test-provider": {"aliases": [host]}},
                "healthcheck": {
                    "test": ["CMD", "node", "-e",
                             "require('net').connect(443, '127.0.0.1').on('connect', function () {this.end()})"],
                    "interval": "1s", "timeout": "2s", "retries": 15,
                },
            },
        },
        # The broker requires a public address. This bridge has no external route
        # and uses part of the former 6to4 relay range for the local TLS fixture.
        "networks": {"test-provider": {"internal": True, "ipam": {"config": [{"subnet": "192.88.99.128/28"}]}}},
    }))
    return overlay, host


def seed(cli, work, host, provider_token):
    base = os.environ.get("WRAPEO_URL", "http://127.0.0.1:8080").rstrip("/")
    manager = os.environ["WRAPEO_AGENT_ADMIN_TOKEN"]

    def api(method, path, token=manager, payload=None):
        data = json.dumps(payload).encode() if payload is not None else None
        headers = {"Content-Type": "application/json"}
        if token:
            headers["Authorization"] = "Bearer " + token
        with urlopen(Request(base + "/v1" + path, data=data, headers=headers, method=method), timeout=15) as result:
            return json.load(result) if result.status != 204 else None

    package = work / "procedure"
    package.mkdir()
    (package / "wrapeo.json").write_text(json.dumps({
        "format_version": 1, "slug": "upgrade-account", "description": "Check a stored provider credential",
        "runtime": "node26-esm", "input_schema": {"type": "object"}, "output_schema": {"type": "object"},
        "operations": [{"name": "summary", "url": f"https://{host}/summary",
                        "secret": "$ACCOUNT_TOKEN", "fields": ["count"]}],
    }))
    (package / "main.mjs").write_text("export const run = (input, ctx) => ctx.request('summary', input);\n")
    version = json.loads(run(cli, "publish", package))["version_id"]
    api("POST", "/admin/procedures/upgrade-account/secrets/approve", payload={"version_id": version})
    agent = api("POST", "/auth/agent-tokens", payload={
        "name": "Upgrade smoke", "scopes": ["catalog:read", "runs:execute"], "ttl_days": 1,
    })
    agent_id = agent["credential"]["id"]
    api("PUT", f"/auth/procedures/upgrade-account/access/{version}/{agent_id}")
    invite = api("POST", "/admin/secret-invitations", payload={
        "agent_token_id": agent_id, "procedure_slug": "upgrade-account",
    })
    session = api("POST", "/secret-sessions", "", {"invitation": invite["invitation"]})
    api("PUT", f"/secret-sessions/procedures/upgrade-account/secrets/ACCOUNT_TOKEN?version_id={version}",
        session["session"], {"value": provider_token})
    return agent["token"]


def smoke(cli, old, revision, work):
    image_keys = ("WRAPEO_CORE_IMAGE", "WRAPEO_RUNNER_IMAGE", "WRAPEO_ANALYTICS_IMAGE")
    env = {key: value for key, value in os.environ.items() if not key.startswith("WRAPEO_")}
    env["WRAPEO_ANALYTICS_DB_PASSWORD"] = os.environ["WRAPEO_ANALYTICS_DB_PASSWORD"]
    project = os.environ["COMPOSE_PROJECT_NAME"]
    provider_token = secrets.token_hex(24)
    overlay, host = provider_overlay(work, os.environ["WRAPEO_ANALYTICS_IMAGE"], provider_token)

    def compose(directory, *args, hybrid=False):
        files = ["-f", "compose.yaml"]
        if hybrid:
            files += ["-f", "compose.hybrid.yaml"]
        files += ["-f", "compose.analytics.yaml", "-f", overlay]
        return run("docker", "compose", "-p", project, *files, *args, cwd=directory, env=env)

    def config(directory):
        return json.loads(compose(directory, "config", "--format", "json"))

    def settings(cfg):
        return {
            "WRAPEO_RUNNER_TOKEN_PATH": cfg["secrets"]["runner-token"]["file"],
            "WRAPEO_SECRET_KEY_PATH": cfg["secrets"]["procedure-key"]["file"],
            "WRAPEO_ANALYTICS_ADMINS_FILE": next(
                volume["source"] for volume in cfg["services"]["analytics"]["volumes"]
                if volume["target"] == "/run/wrapeo/analytics-admins.json"
            ),
        }

    def check_run(agent, *, wrong_key=False):
        result = subprocess.run([cli, "run", "upgrade-account", "--input", "{}"], capture_output=True,
                                timeout=60, env={**os.environ, "WRAPEO_TOKEN": agent})
        output = json.loads(result.stdout)
        if wrong_key:
            require(result.returncode == 1 and output["status"] == "failed"
                    and output.get("error", {}).get("code") == "procedure_error",
                    f"wrong key: unexpected CLI exit {result.returncode} and run status {output['status']}")
        else:
            require(result.returncode == 0 and output["status"] == "succeeded" and output["output"] == {"count": 42},
                    "credentialed procedure did not receive the expected authenticated provider response")
        return output["run_id"]

    def check_analytics(history):
        run("python3", Path(__file__).with_name("smoke-analytics.py"), "--cli", cli, "--history-run", history)

    def sql(directory, query, *, hybrid=False):
        return compose(directory, "exec", "-T", "postgres", "psql", "-X", "-U", "wrapeo", "-d", "wrapeo",
                       "-v", "ON_ERROR_STOP=1", "-Atc", query, hybrid=hybrid).decode().strip()

    version = revision + "-upgrade"
    images = [os.environ[key] + "-upgrade" for key in image_keys]
    for key, image in zip(image_keys, images, strict=True):
        run("docker", "tag", os.environ[key], image)
    run("bash", "scripts/build-company.sh", work, version, images[0], images[2], images[1])
    run("tar", "-xzf", work / f"wrapeo-company-{version}.tar.gz", "-C", work)
    new = work / f"wrapeo-company-{version}"

    active, hybrid = old, False
    try:
        # Preserve the effective original settings in the old installation's .env.
        with (old / ".env").open("a") as dotenv:
            for key in ("WRAPEO_TOKEN", "WRAPEO_POSTGRES_PASSWORD", "WRAPEO_AGENT_ADMIN_TOKEN",
                        "WRAPEO_ANALYTICS_ORIGIN", "WRAPEO_ANALYTICS_DATABASE_URL",
                        "WRAPEO_PORT", "WRAPEO_ANALYTICS_PORT"):
                if key in os.environ:
                    print(f"{key}={os.environ[key]}", file=dotenv)
        compose(old, "up", "-d", "--wait", "--wait-timeout", "90")
        agent = seed(cli, work, host, provider_token)
        history = check_run(agent)
        old_cfg = config(old)
        paths = settings(old_cfg)
        credentials = {path: Path(path).read_bytes() for path in paths.values()}

        # Copy the old settings, using the new archive's image manifest and the old
        # installation's resolved mount paths.
        new_env = new / ".env"
        lines = (old / ".env").read_text().splitlines()
        lines = [line for line in lines if line.partition("=")[0] not in image_keys]
        new_env.touch(mode=0o600)
        new_env.write_text("\n".join(lines + [f"{key}={json.dumps(path)}" for key, path in paths.items()]) + "\n" +
                           (new / "release-images.env").read_text())
        new_cfg = config(new)
        require(old_cfg["name"] == new_cfg["name"] and old_cfg["volumes"] == new_cfg["volumes"],
                "the upgrade selected a different Compose project or persistent volume")
        require(settings(new_cfg) == paths, "the upgrade selected different credential files")
        for service, image in zip(("core", "runner", "analytics"), images, strict=True):
            require(new_cfg["services"][service]["image"] == image, f"{service} did not select its new release image")

        active = new
        compose(new, "up", "-d", "--wait", "--wait-timeout", "90")
        for service, image in zip(("core", "runner", "analytics"), images, strict=True):
            container = compose(new, "ps", "-q", service).decode().strip()
            require(run("docker", "inspect", "-f", "{{.Config.Image}}", container).decode().strip() == image,
                    f"{service} did not start using its new release image")
        require(check_run(agent) != history, "the upgraded deployment did not execute a new run")
        check_analytics(history)

        correct_env = new_env.read_text()
        wrong_key = work / "wrong-key"
        wrong_key.write_text(secrets.token_hex(32))
        wrong_key.chmod(0o444)
        new_env.write_text(correct_env + f"WRAPEO_SECRET_KEY_PATH={json.dumps(str(wrong_key))}\n")
        try:
            compose(new, "up", "-d", "--force-recreate", "--no-deps", "--wait", "--wait-timeout", "90", "core")
            check_run(agent, wrong_key=True)
        finally:
            new_env.write_text(correct_env)
            compose(new, "up", "-d", "--force-recreate", "--no-deps", "--wait", "--wait-timeout", "90", "core")

        # Preserve a deployment-specific PUBLIC restriction and restore the
        # dedicated Analytics role before allowing reader traffic.
        restrictions = ("REVOKE TEMPORARY, CONNECT ON DATABASE wrapeo FROM PUBLIC; "
                        "REVOKE USAGE ON SCHEMA public FROM PUBLIC")
        sql(new, restrictions)
        compose(new, "stop", "core", "runner", "analytics")
        dump = compose(new, "exec", "-T", "postgres", "pg_dump", "-U", "wrapeo", "-d", "wrapeo", "-Fc")
        with new_env.open("a") as dotenv:
            print(f"""WRAPEO_SEARCH_MODE=hybrid
WRAPEO_EMBEDDING_BASE_URL=https://{host}/v1
WRAPEO_EMBEDDING_MODEL=fixture
WRAPEO_EMBEDDING_DIMENSIONS=2
WRAPEO_EMBEDDING_REVISION=fixture-v1
WRAPEO_SEARCH_MIN_COSINE=0.5""", file=dotenv)
        hybrid = True
        compose(new, "up", "-d", "--wait", "--wait-timeout", "60", "postgres", hybrid=True)
        sql(new, "CREATE EXTENSION IF NOT EXISTS vector", hybrid=True)
        run("docker", "compose", "-p", project, "-f", "compose.yaml", "-f", "compose.hybrid.yaml",
            "exec", "-T", "postgres", "pg_restore", "-U", "wrapeo", "-d", "wrapeo",
            "--no-owner", "--no-acl", "--single-transaction", input=dump, cwd=new, env=env)
        sql(new, restrictions, hybrid=True)
        run("sh", "provision-analytics.sh", "-p", project, "-f", "compose.yaml", "-f", "compose.hybrid.yaml",
            cwd=new, env=env)
        check_acl = """SELECT
            NOT has_database_privilege('wrapeo_analytics', current_database(), 'TEMP')
            AND NOT has_schema_privilege('wrapeo_analytics', 'public', 'CREATE')
            AND NOT EXISTS (
                SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
                WHERE n.nspname = 'public' AND c.relkind IN ('r', 'p')
                AND has_table_privilege('wrapeo_analytics', c.oid, 'SELECT,INSERT,UPDATE,DELETE,TRUNCATE')
            )
            AND has_table_privilege('wrapeo_analytics', 'analytics_procedures_v1', 'SELECT')
            AND has_table_privilege('wrapeo_analytics', 'analytics_versions_v1', 'SELECT')
            AND has_table_privilege('wrapeo_analytics', 'analytics_runs_v1', 'SELECT')"""
        require(sql(new, check_acl, hybrid=True) == "t", "the migrated Analytics reader has incorrect privileges")
        compose(new, "up", "-d", "--wait", "--wait-timeout", "90", hybrid=True)
        require(check_run(agent) != history, "the hybrid deployment did not execute a new run")
        check_analytics(history)
        require(all(Path(path).read_bytes() == value for path, value in credentials.items()),
                "the deployment changed existing credential files")
    except Exception:
        try:
            print(compose(active, "logs", "--tail", "100", hybrid=hybrid).decode(errors="replace"))
        except subprocess.CalledProcessError:
            pass
        raise
    finally:
        compose(active, "down", "--volumes", "--remove-orphans", hybrid=hybrid)

    print("Both release bundles used the original credentials and volume. The hybrid restore retained Analytics "
          "history and credentialed execution with the restored database permissions.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--cli", type=Path, required=True)
    parser.add_argument("--company", type=Path, required=True)
    parser.add_argument("--revision", required=True)
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="wrapeo-upgrade-") as directory:
        smoke(args.cli.resolve(strict=True), args.company.resolve(strict=True), args.revision, Path(directory))
