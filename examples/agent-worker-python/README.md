# Minimal third-party SolidPing worker (Python)

A reference third-party worker: under 400 lines of Python that speak the
[agent WebSocket protocol](https://docs.solidping.io/internal/agent-websocket-protocol)
directly, without the `solidping` binary.

It enrolls with a one-shot enrollment token, reconnects with signed headers,
claims jobs of its private location, runs `tcp` checks and reports their
results. It does not handle sealed secrets, tunnels, captures or key rotation:
jobs that need them get an error result.

For most needs, the standard agent plus a
[check plugin](https://docs.solidping.io/features/plugins) is simpler. Use this
as a starting point only when the probe has to live in your own stack.

## Run it

Requirements: [uv](https://docs.astral.sh/uv/) and the
[age](https://age-encryption.org) CLI 1.3 or later on `PATH` (`age-keygen -pq`
generates the post-quantum sealing key the server requires). The dependencies
are declared inline at the top of `worker.py` (PEP 723): uv installs them, and
the right Python, on the first run.

```bash
# 1. In the dashboard, create a private location and mint an enrollment token.
# 2. First run: enroll.
SP_SERVER_URL=https://solidping.example.com \
SP_ENROLLMENT_TOKEN=spe_... \
uv run worker.py

# Later runs reconnect with the saved identity.
SP_SERVER_URL=https://solidping.example.com uv run worker.py
```

| Variable | Default | |
|---|---|---|
| `SP_SERVER_URL` | | Base URL of the SolidPing server. |
| `SP_ENROLLMENT_TOKEN` | | The `spe_` token, needed on the first run only. |
| `SP_KEYS_FILE` | `worker-keys.json` | Where the identity (both private keys and the agent UID) is kept. Keep it secret. |
| `SP_AGENT_NAME` | `python-worker` | Name shown in the dashboard. |

Then create a `tcp` check targeting the private location: its results come
from this worker.
