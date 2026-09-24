"""JivApiError is the typed form of the registry's teaching error (FR-802) at
the HTTP boundary: code, message, what_failed, why, example, details — the
fields a consumer needs to read, fix and retry. Field names keep the
contract's wire spelling (snake_case) so triage maps one-to-one between a
server response and this error."""

from __future__ import annotations

from typing import Any


class JivApiError(Exception):
    """A named, teaching error returned by the jiv ledger (FR-802)."""

    def __init__(
        self,
        *,
        code: str,
        message: str,
        what_failed: str | None = None,
        why: str | None = None,
        example: str | None = None,
        details: Any = None,
        status: int | None = None,
    ) -> None:
        super().__init__(f"{code}: {message}")
        self.code = code
        self.message = message
        self.what_failed = what_failed
        self.why = why
        self.example = example
        self.details = details
        self.status = status
