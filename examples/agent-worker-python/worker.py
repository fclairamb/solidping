#!/usr/bin/env -S uv run --script
# /// script
# requires-python = ">=3.11"
# dependencies = [
#     "websockets>=14",
#     "cryptography>=42",
# ]
# ///
"""Minimal third-party SolidPing worker speaking the agent WebSocket protocol.

It speaks the agent WebSocket protocol described in
https://docs.solidping.io/internal/agent-websocket-protocol: it enrolls with a one-shot
enrollment token, reconnects with signed headers, claims jobs, runs `tcp`
checks and sends their results back.

It is a reference, not a product: one check type, no sealed secrets, no
tunnels, no captures. Read it next to the protocol page.

Requirements: uv (https://docs.astral.sh/uv/), which reads the dependencies
from the block above, and the age CLI 1.3 or later on PATH (`age-keygen -pq`
generates the post-quantum sealing key the server requires at enrollment).

    SP_SERVER_URL=https://solidping.example.com \
    SP_ENROLLMENT_TOKEN=spe_... \
    uv run worker.py

The identity is saved to SP_KEYS_FILE (default ./worker-keys.json) after the
first enrollment; later runs reconnect with it and need no token.
"""

from __future__ import annotations

import asyncio
import base64
import hashlib
import json
import logging
import os
import re
import secrets
import subprocess
import sys
import time
from datetime import UTC, datetime
from pathlib import Path
from typing import Any

import websockets
from cryptography.hazmat.primitives import serialization
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey

WS_PATH = "/api/v1/agent/ws"
# What this worker is, sent as the first frame of every connection. It has its
# own versions: only the software "solidping" follows the server's.
WORKER_VERSION = "1.0.0"
DESCRIPTION = {
    "software": "python-worker-example",
    "version": WORKER_VERSION,
    # The server hands it jobs of these types only.
    "checkTypes": ["tcp"],
    # No "stored-credentials": it never gets a check with sealed secrets.
    "capabilities": ["ipv4"],
}
MAX_JOBS = 5
FALLBACK_POLL_S = 60.0
REQUEST_TIMEOUT_S = 30.0

# Result statuses (checkerdef.Status).
STATUS_UP, STATUS_DOWN, STATUS_TIMEOUT, STATUS_ERROR = 3, 4, 5, 6

log = logging.getLogger("worker")


# --- identity -----------------------------------------------------------------


def b64(raw: bytes) -> str:
    return base64.b64encode(raw).decode()


def load_or_create_identity(path: Path) -> dict[str, Any]:
    """Return the persisted identity, generating its two keys on first run."""
    if path.exists():
        return json.loads(path.read_text())

    signing = Ed25519PrivateKey.generate()
    seed = signing.private_bytes(
        serialization.Encoding.Raw, serialization.PrivateFormat.Raw, serialization.NoEncryption()
    )
    public = signing.public_key().public_bytes(serialization.Encoding.Raw, serialization.PublicFormat.Raw)

    # The sealing key: a hybrid (ML-KEM-768 + X25519) age identity. The server
    # refuses a classic X25519 key at enrollment (SEALING_KEY_CLASSIC).
    identity = subprocess.run(["age-keygen", "-pq"], check=True, capture_output=True, text=True).stdout
    identity = next(line for line in identity.splitlines() if line.startswith("AGE-SECRET-KEY-PQ-1"))
    recipient = subprocess.run(
        ["age-keygen", "-y"], input=identity, check=True, capture_output=True, text=True
    ).stdout.strip()

    data = {
        "ed25519Seed": b64(seed),
        "ed25519PublicKey": b64(public),
        "ageIdentity": identity,
        "ageRecipient": recipient,
    }
    save_identity(path, data)

    return data


def save_identity(path: Path, data: dict[str, Any]) -> None:
    # Both private keys are in this file: keep it readable by the owner only.
    path.write_text(json.dumps(data, indent=2))
    path.chmod(0o600)


def signed_headers(identity: dict[str, Any], boot_id: str) -> dict[str, str]:
    """Headers of a signed reconnect (v2 challenge, no body)."""
    timestamp = datetime.now(UTC).strftime("%Y-%m-%dT%H:%M:%SZ")
    nonce = secrets.token_hex(8)
    body_hash = hashlib.sha256(b"").hexdigest()
    challenge = f"v2|GET|{WS_PATH}|{timestamp}|{nonce}|{body_hash}".encode()
    key = Ed25519PrivateKey.from_private_bytes(base64.b64decode(identity["ed25519Seed"]))

    return {
        "X-Sp-Agent-Uid": identity["agentUid"],
        "X-Sp-Timestamp": timestamp,
        "X-Sp-Nonce": nonce,
        "X-Sp-Signature": b64(key.sign(challenge)),
        "X-Sp-Signature-Version": "2",
        "X-Sp-Agent-Boot-Id": boot_id,
    }


# --- connection ---------------------------------------------------------------


class Connection:
    """One WebSocket connection: correlated requests and a wake-up signal."""

    def __init__(self, ws: Any) -> None:
        self.ws = ws
        self.pending: dict[str, asyncio.Future[dict[str, Any]]] = {}
        # Set by a jobs-available hint, and after each acknowledged result:
        # the job is rescheduled then, so the next claim learns when it is due.
        self.wake = asyncio.Event()

    async def read_pump(self) -> None:
        async for raw in self.ws:
            frame = json.loads(raw)
            kind = frame.get("type")

            if kind == "jobs-available":
                self.wake.set()
            elif frame.get("id") in self.pending:
                self.pending.pop(frame["id"]).set_result(frame)
            elif kind in ("upload-request", "trace-request", "upgrade", "rotate-key-request"):
                # Unsolicited requests this worker does not implement. It never
                # reports a capture, a network failure or `rotate-key`, and it
                # announces autoUpgrade: false, so the server should not send
                # them; ignoring them is always allowed.
                log.debug("ignoring %s", kind)
            else:
                # Unknown frame types must be ignored: new ones are added
                # without a protocol version bump.
                log.debug("ignoring frame %s", kind)

    async def request(self, frame: dict[str, Any]) -> dict[str, Any]:
        frame["id"] = secrets.token_hex(8)
        future: asyncio.Future[dict[str, Any]] = asyncio.get_running_loop().create_future()
        self.pending[frame["id"]] = future

        try:
            await self.ws.send(json.dumps(frame))
            response = await asyncio.wait_for(future, REQUEST_TIMEOUT_S)
        finally:
            self.pending.pop(frame["id"], None)

        if response["type"] == "error":
            raise RuntimeError(f"{response.get('code')}: {response.get('title')}")

        return response


def ws_url(server_url: str) -> str:
    return re.sub(r"^http", "ws", server_url.rstrip("/")) + WS_PATH


async def recv_json(ws: Any) -> dict[str, Any]:
    return json.loads(await asyncio.wait_for(ws.recv(), REQUEST_TIMEOUT_S))


async def describe(ws: Any, hello: dict[str, Any]) -> None:
    """Say what this worker is, as soon as the identity hello arrived."""
    if not hello.get("acceptsDescription"):
        raise RuntimeError("this server is older than v0.78, which this worker needs")

    await ws.send(json.dumps({"type": "describe", "autoUpgrade": False, **DESCRIPTION}))


async def enroll(server_url: str, token: str, identity: dict[str, Any], path: Path, boot_id: str) -> Any:
    """First connection: present the token, send enroll, keep the identity."""
    ws = await websockets.connect(ws_url(server_url), additional_headers={"Authorization": f"Bearer {token}"})

    hello = await recv_json(ws)
    if "mlkem768x25519" not in hello.get("sealingKinds", []):
        raise RuntimeError("this server does not seal to hybrid keys: it is older than this worker supports")

    await ws.send(
        json.dumps(
            {
                "type": "enroll",
                "id": secrets.token_hex(8),
                "name": os.environ.get("SP_AGENT_NAME", "python-worker"),
                "ed25519PublicKey": identity["ed25519PublicKey"],
                "x25519PublicKey": identity["ageRecipient"],
                "bootId": boot_id,
                "version": WORKER_VERSION,
                "autoUpgrade": False,
            }
        )
    )

    enrolled = await recv_json(ws)
    if enrolled["type"] != "enrolled":
        raise RuntimeError(f"enrollment refused: {enrolled.get('code')}: {enrolled.get('title')}")

    identity.update(agentUid=enrolled["agentUid"], region=enrolled["region"])
    save_identity(path, identity)
    log.info("enrolled as %s in region %s", enrolled["agentUid"], enrolled["region"])

    await describe(ws, await recv_json(ws))  # the identity hello that follows `enrolled`

    return ws


async def reconnect(server_url: str, identity: dict[str, Any], boot_id: str) -> Any:
    """Later connections: signed headers, then the identity hello."""
    ws = await websockets.connect(ws_url(server_url), additional_headers=signed_headers(identity, boot_id))
    hello = await recv_json(ws)
    log.info("connected as %s in region %s (server %s)", hello["agentUid"], hello["region"], hello.get("serverVersion"))
    await describe(ws, hello)

    return ws


# --- checks -------------------------------------------------------------------

_DURATION = re.compile(r"(\d+(?:\.\d+)?)(ns|us|µs|ms|s|m|h)")
_UNIT_S = {"ns": 1e-9, "us": 1e-6, "µs": 1e-6, "ms": 1e-3, "s": 1, "m": 60, "h": 3600}


def parse_go_duration(value: Any, default: float) -> float:
    """Parse a Go duration string ("10s", "1m30s") into seconds."""
    if not isinstance(value, str) or not value:
        return default

    parts = _DURATION.findall(value)

    return sum(float(number) * _UNIT_S[unit] for number, unit in parts) or default


async def run_tcp(config: dict[str, Any]) -> tuple[int, dict[str, Any], dict[str, Any]]:
    host, port = config.get("host"), config.get("port")
    if not host or not port:
        return STATUS_ERROR, {}, {"error": "this worker needs a tcp check with host and port"}

    timeout = parse_go_duration(config.get("timeout"), 10.0)
    started = time.perf_counter()

    try:
        _, writer = await asyncio.wait_for(asyncio.open_connection(host, port), timeout)
    except TimeoutError:
        return STATUS_TIMEOUT, {}, {"host": host, "port": port, "error": f"connection timed out after {timeout}s"}
    except OSError as err:
        return STATUS_DOWN, {}, {"host": host, "port": port, "error": str(err)}

    connect_ms = (time.perf_counter() - started) * 1000
    writer.close()

    return STATUS_UP, {"connection_time_ms": connect_ms}, {"host": host, "port": port}


async def run_job(conn: Connection, job: dict[str, Any]) -> None:
    # A claim may hand a job out up to 30 s before it is due: wait for it.
    if job.get("scheduledAt"):
        due = datetime.fromisoformat(job["scheduledAt"].replace("Z", "+00:00"))
        await asyncio.sleep(max(0.0, (due - datetime.now(UTC)).total_seconds()))

    exec_start = datetime.now(UTC)
    started = time.perf_counter()

    if job.get("configSealed") or job.get("tunnel") or job.get("tunnelHops"):
        status, metrics, output = STATUS_ERROR, {}, {"error": "sealed secrets and tunnels are not supported here"}
    elif job["type"] != "tcp":
        status, metrics, output = STATUS_ERROR, {}, {"error": f"check type {job['type']} is not supported here"}
    else:
        status, metrics, output = await run_tcp(job.get("config") or {})

    result = {
        "type": "result",
        "jobUid": job["uid"],
        "status": status,
        "duration": (time.perf_counter() - started) * 1000,  # milliseconds
        "metrics": metrics,
        "output": output,
        "execStart": exec_start.isoformat().replace("+00:00", "Z"),
    }

    try:
        ack = await conn.request(result)
        log.info("job %s: status %d, next run at %s", job["uid"][:8], status, ack.get("nextScheduledAt"))
        conn.wake.set()
    except RuntimeError as err:
        # NOT_FOUND: the check was deleted meanwhile. Anything else: the lease
        # was lost. Either way the server reschedules on its own.
        log.warning("result for job %s refused: %s", job["uid"][:8], err)


async def serve(conn: Connection) -> None:
    """Claim, run, report, until the connection drops."""
    while True:
        jobs = await conn.request({"type": "claim", "maxJobs": MAX_JOBS, "autoUpgrade": False})

        for job in jobs.get("jobs", []):
            asyncio.create_task(run_job(conn, job))

        wait = jobs.get("retryInMs", 0) / 1000 or FALLBACK_POLL_S
        conn.wake.clear()

        try:
            await asyncio.wait_for(conn.wake.wait(), min(wait, FALLBACK_POLL_S))
        except TimeoutError:
            pass


async def main() -> None:
    logging.basicConfig(level=logging.INFO, format="%(asctime)s %(levelname)s %(message)s")
    server_url = os.environ["SP_SERVER_URL"]
    path = Path(os.environ.get("SP_KEYS_FILE", "worker-keys.json"))
    identity = load_or_create_identity(path)
    # One boot ID per process: a new one tells the server to free the leases
    # of the previous process right away.
    boot_id = secrets.token_hex(16)
    backoff = 5.0

    while True:
        try:
            if "agentUid" in identity:
                ws = await reconnect(server_url, identity, boot_id)
            else:
                ws = await enroll(server_url, os.environ["SP_ENROLLMENT_TOKEN"], identity, path, boot_id)

            backoff = 5.0
            conn = Connection(ws)
            pump = asyncio.create_task(conn.read_pump())
            served = asyncio.create_task(serve(conn))
            await asyncio.wait({pump, served}, return_when=asyncio.FIRST_COMPLETED)
            pump.cancel()
            served.cancel()
            await ws.close()
        except websockets.InvalidStatus as err:
            # 401 / 403 before the upgrade: a bad token, a revoked agent.
            log.error("connection refused: HTTP %s", err.response.status_code)
            if err.response.status_code in (401, 403) and "agentUid" not in identity:
                sys.exit(1)
        except (OSError, RuntimeError, websockets.ConnectionClosed, TimeoutError) as err:
            log.warning("connection lost: %s", err)

        await asyncio.sleep(backoff)
        backoff = min(backoff * 2, 60.0)


if __name__ == "__main__":
    asyncio.run(main())
