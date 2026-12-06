# Run a protected procedure with a test API token

This example runs entirely on your machine. It uses a fresh PostgreSQL container, a native Core, and a loopback test API on ports 18141 and 18142. Use Docker, Go, Python 3, curl, and OpenSSL. Run the blocks below in order from the repository root in a fresh Bash shell.

## 1. Start the test services

```bash
set -euo pipefail
make cli core

example_dir=$(mktemp -d)
trap 'if [ -n "${core_pid:-}" ]; then kill "$core_pid" 2>/dev/null || true; wait "$core_pid" 2>/dev/null || true; fi
      if [ -n "${mock_pid:-}" ]; then kill "$mock_pid" 2>/dev/null || true; wait "$mock_pid" 2>/dev/null || true; fi
      if [ -n "${postgres:-}" ]; then docker stop "$postgres" >/dev/null; fi
      rm -rf "$example_dir"' EXIT

postgres=$(docker run --rm -d -p 127.0.0.1::5432 \
  -e POSTGRES_USER=wrapeo -e POSTGRES_DB=wrapeo \
  -e POSTGRES_PASSWORD=wrapeo-example postgres:17-alpine)
for attempt in {1..30}; do
  docker exec "$postgres" pg_isready -h 127.0.0.1 -U wrapeo -d wrapeo >/dev/null 2>&1 && break
  sleep 1
done
pg_addr=$(docker port "$postgres" 5432/tcp)
operator_token=$(openssl rand -hex 32)
manager_token=$(openssl rand -hex 32)
example_core=http://127.0.0.1:18141
(umask 077; openssl rand -hex 32 > "$example_dir/provider.token")
python3 examples/account-summary/mock_provider.py "$example_dir/provider.token" &
mock_pid=$!

start_core() {
  WRAPEO_TOKEN="$operator_token" WRAPEO_AGENT_ADMIN_TOKEN="$manager_token" \
    WRAPEO_DATABASE_URL="postgres://wrapeo:wrapeo-example@$pg_addr/wrapeo?sslmode=disable" \
    WRAPEO_LISTEN_ADDR=127.0.0.1:18141 WRAPEO_SEARCH_MODE=lexical \
    WRAPEO_CONNECTIONS_FILE="${1:-}" ./bin/wrapeo-core > "$example_dir/core.log" 2>&1 &
  core_pid=$!
  for attempt in {1..50}; do
    kill -0 "$core_pid" 2>/dev/null || break
    if curl --noproxy 127.0.0.1 -sS -o /dev/null "$example_core/v1/auth/whoami" 2>/dev/null; then
      return 0
    fi
    sleep 0.1
  done
  cat "$example_dir/core.log" >&2
  return 1
}

manage() {
  printf 'Authorization: Bearer %s\n' "$manager_token" |
    curl --noproxy 127.0.0.1 -fsS -H @- -H 'Content-Type: application/json' "$@"
}

start_core
```

## 2. Publish and configure the connection

Publish as the Core operator. Use the resulting version ID to bind the `billing` connection to the test API. Core loads the mapping on startup.

```bash
WRAPEO_URL="$example_core" WRAPEO_TOKEN="$operator_token" \
  ./bin/wrapeo publish ./examples/account-summary > "$example_dir/version.json"
version_id=$(python3 -c 'import json, sys; print(json.load(sys.stdin)["version_id"])' < "$example_dir/version.json")
access="$example_core/v1/auth/procedures/account-summary/access"
manage -X PUT -d '{"protected":true}' "$access"

python3 - "$example_dir" "$version_id" <<'PY'
import json
import sys
from pathlib import Path

root = Path(sys.argv[1]).resolve()
binding = {
    "name": "billing",
    "version_id": sys.argv[2],
    "url": "http://127.0.0.1:18142/summary",
    "token_file": str(root / "provider.token"),
    "query": ["month"],
    "output": ["count"],
}
(root / "connections.json").write_text(json.dumps([binding]))
PY

kill "$core_pid"
wait "$core_pid"
start_core "$example_dir/connections.json"
```

## 3. Test the agent before and after the grant

Issue an ordinary scoped agent token. The administration calls below use the same API as Analytics. The CLI only gets the agent's Wrapeo token.

```bash
manage -X POST -d '{"name":"Local example","scopes":["catalog:read","runs:execute"],"ttl_days":1}' \
  "$example_core/v1/auth/agent-tokens" > "$example_dir/agent.json"
agent_token=$(python3 -c 'import json, sys; print(json.load(sys.stdin)["token"])' < "$example_dir/agent.json")
agent_id=$(python3 -c 'import json, sys; print(json.load(sys.stdin)["credential"]["id"])' < "$example_dir/agent.json")
grant="$access/$version_id/$agent_id"

# Expected: HTTP 404 before granting access.
if WRAPEO_URL="$example_core" WRAPEO_TOKEN="$agent_token" \
  ./bin/wrapeo run account-summary --input '{"month":"2026-11"}'; then
  echo 'Expected Core to deny the run before the grant.' >&2
  exit 1
fi

manage -X PUT "$grant"

WRAPEO_URL="$example_core" WRAPEO_TOKEN="$agent_token" \
  ./bin/wrapeo find account-summary
WRAPEO_URL="$example_core" WRAPEO_TOKEN="$agent_token" \
  ./bin/wrapeo run account-summary --input '{"month":"2026-11"}' | tee "$example_dir/run.json"

python3 - "$example_dir" <<'PY'
import json
import sys
from pathlib import Path

root = Path(sys.argv[1])
receipt = (root / "run.json").read_text()
run = json.loads(receipt)
assert run["executor_kind"] == "core-http" and run["status"] == "succeeded"
assert run["output"] == {"count": 3}
assert (root / "provider.token").read_text().strip() not in receipt
print("Verified that the CLI received only the approved result.")
PY
```

## 4. Rotate the test token and revoke the grant

In this fixture the API and Core read the same generated file on each request. Replacing it lets you verify rotation without restarting Core. A real API issues its own replacement token.

```bash
(umask 077; openssl rand -hex 32 > "$example_dir/provider.next")
mv "$example_dir/provider.next" "$example_dir/provider.token"

WRAPEO_URL="$example_core" WRAPEO_TOKEN="$agent_token" \
  ./bin/wrapeo run account-summary --input '{"month":"2026-11"}'

manage -X DELETE "$grant"

# Expected: HTTP 404 again.
if WRAPEO_URL="$example_core" WRAPEO_TOKEN="$agent_token" \
  ./bin/wrapeo run account-summary --input '{"month":"2026-11"}'; then
  echo 'Expected Core to deny the run after revocation.' >&2
  exit 1
fi
```

Exit the Bash shell to stop the processes and remove the temporary database and files. This local setup demonstrates the data flow. In deployment, keep token files on a Core host that the agent cannot administer. [Company deployment instructions](../../deploy/company/README.md#configure-a-procedure-connection)
