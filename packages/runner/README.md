# Wrapeo Runner

Runner claims jobs from Core and verifies the digest before running each procedure in a fresh gVisor sandbox. Its image contains Node.js 26 and `runsc`. A procedure can export `run(input)` or `run(input, ctx)`. Core handles approved `ctx.request(operation, params)` calls and public JSON HTTPS GET through `fetch`.

The main Compose stack runs Runner with an unprivileged user, a read-only container filesystem, a dedicated scratch directory, and CPU, memory, swap, and PID limits. Each procedure sees a separate read-only Node root and package, a small writable workspace, and a fresh environment. The guest has no external network. Runner uses a separate internal network to reach Core without a Docker socket.

- `WRAPEO_RUNNER_CORE_URL` supplies Core's private base URL.
- `WRAPEO_RUNNER_TOKEN_FILE` or `WRAPEO_RUNNER_TOKEN` supplies the Runner credential shared with Core.
- `WRAPEO_RUNNER_CONCURRENCY` defaults to 2 slots.
- `WRAPEO_RUNNER_LISTEN_ADDR` defaults to `:8081`. `/healthz` checks the supervisor. `/readyz` requires a successful probe in a real sandbox. The image's Compose healthcheck uses `/wrapeo-runner ready`.

The Runner renews each job lease until completion. If Core rejects the lease, Runner cancels the sandbox and removes its state. Smoke tests run a real procedure through the company Compose stack. [Deployment](../../deploy/company/README.md)
