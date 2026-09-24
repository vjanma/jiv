# Hand-written ergonomic layer over the generated jiv_client package
# (clients/python/jiv_client, generated from contracts/http/openapi.yaml).
"""jiv — Python HTTP client for the jiv claim ledger (WS9.2)."""

from ._client import JivClient
from .errors import JivApiError

__all__ = ["JivApiError", "JivClient"]
