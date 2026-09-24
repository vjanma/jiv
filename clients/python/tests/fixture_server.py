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


def _route(path: str, authorization: str | None) -> tuple[int, str]:
    """Returns the (status, fixture) the recorded ledger answers with for a
    request. Verb calls require a bearer credential; a credential the recorded
    ledger rejects (the expired per-run token of contracts/identity/tokens.md
    §3) gets the frozen E_TOKEN_EXPIRED body."""
    if path == "/v0/init":
        return 200, "init.success.json"
    if path == "/v0/compare":
        return 400, "error.not-implemented.json"
    token = authorization[len("Bearer ") :] if authorization is not None and authorization.startswith("Bearer ") else None
    if not token or token == "expired-token":
        return 401, "error.token-expired.json"
    return {
        "/v0/intend": (200, "intend.success.json"),
        "/v0/verify": (200, "verify.success.json"),
        "/v0/admit": (200, "admit.success.json"),
    }.get(path, (500, "error.not-implemented.json"))


class FixtureServer:
    """Record-and-replay server over clients/fixtures/. Context-manager."""

    def __init__(self) -> None:
        self.requests: list[dict[str, Any]] = []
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
                status, fixture_name = _route(record["path"], record["authorization"])
                payload = (FIXTURES_DIR / fixture_name).read_bytes()
                self.send_response(status)
                self.send_header("content-type", "application/json")
                self.send_header("content-length", str(len(payload)))
                self.end_headers()
                self.wfile.write(payload)

            def log_message(self, *_: object) -> None:
                pass  # keep the test output clean

        return Handler
