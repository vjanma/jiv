# Contract-fixture server for the Python client test suites. It serves the
# recorded JSON bodies under clients/fixtures/ — shapes taken from the FROZEN
# contract — and records every request so tests can assert what the client
# actually sent. This is NOT a jiv ledger server: no WS6 server exists yet
# (BUILD-PLAN WS6), which is exactly why the clients are tested against
# recorded bodies.
#
# Routing rules mirror clients/typescript/test/server.ts and are documented in
# clients/fixtures/README.md. The server is stdlib-only so each client's test
# suite runs standalone (NFR-04 portability).
from __future__ import annotations

import json
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from typing import Any
from urllib.parse import parse_qs, urlsplit

FIXTURES_DIR = Path(__file__).resolve().parents[2] / "fixtures"


def _route(path: str, authorization: str | None, journey: bool = False) -> tuple[int, str]:
    """Returns the (status, fixture) the recorded ledger answers with for a
    request. Verb calls require a bearer credential; a credential the recorded
    ledger rejects (the expired per-run token of contracts/identity/tokens.md
    §3) gets the frozen E_TOKEN_EXPIRED body.

    Journey mode (WS9.3) serves the bodies the Go SDK produced
    (clients/fixtures/sdk-go/) on the verb paths, so the cross-SDK conformance
    battery runs the produced claim fixtures through this client end to end."""
    if path == "/v0/init":
        return 200, "init.success.json"
    if path == "/v0/compare":
        return 400, "error.not-implemented.json"
    token = authorization[len("Bearer ") :] if authorization is not None and authorization.startswith("Bearer ") else None
    if not token or token == "expired-token":
        return 401, "error.token-expired.json"
    if journey:
        name = path[len("/v0/") :]
        if name in ("intend", "claim", "verify", "admit"):
            return 200, f"sdk-go/{name}.json"
        # The T-52 revoke stub's refusal, exactly as the Go SDK produced it.
        return 500, "sdk-go/error.not-implemented.json"
    return {
        "/v0/intend": (200, "intend.success.json"),
        "/v0/verify": (200, "verify.success.json"),
        "/v0/admit": (200, "admit.success.json"),
    }.get(path, (500, "error.not-implemented.json"))


class FixtureServer:
    """Record-and-replay server over clients/fixtures/. Context-manager.

    With journey=True, verb paths serve the Go SDK-produced bodies
    (clients/fixtures/sdk-go/) for the WS9.3 cross-SDK conformance battery."""

    def __init__(self, journey: bool = False) -> None:
        self.requests: list[dict[str, Any]] = []
        self._journey = journey
        self._server = ThreadingHTTPServer(("127.0.0.1", 0), self._make_handler())
        self._thread = threading.Thread(target=self._server.serve_forever, daemon=True)
        self._thread.start()

    @property
    def url(self) -> str:
        host, port = self._server.server_address[:2]
        return f"http://{host}:{port}"

    def close(self) -> None:
        self._server.shutdown()
        self._server.server_close()

    def __enter__(self) -> FixtureServer:
        return self

    def __exit__(self, *_: object) -> None:
        self.close()

    def _make_handler(self) -> type[BaseHTTPRequestHandler]:
        requests = self.requests
        journey = self._journey

        class Handler(BaseHTTPRequestHandler):
            def do_POST(self) -> None:  # noqa: N802 (http.server API)
                length = int(self.headers.get("content-length") or 0)
                raw = self.rfile.read(length)
                split = urlsplit(self.path)
                record = {
                    "path": split.path,
                    "query": {key: values[0] for key, values in parse_qs(split.query).items()},
                    "authorization": self.headers.get("authorization"),
                    "body": json.loads(raw) if raw else None,
                }
                requests.append(record)
                status, fixture_name = _route(record["path"], record["authorization"], journey)
                payload = (FIXTURES_DIR / fixture_name).read_bytes()
                self.send_response(status)
                self.send_header("content-type", "application/json")
                self.send_header("content-length", str(len(payload)))
                self.end_headers()
                self.wfile.write(payload)

            def log_message(self, *_: object) -> None:
                pass  # keep the test output clean

        return Handler
