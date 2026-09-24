"""JivClient is the hand-written ergonomic layer over the generated engine in
jiv_client (clients/python/jiv_client). The generated code owns every path,
schema and operation (one-to-one with contracts/http/openapi.yaml, Article VI
parity); this module adds only what generation cannot: a constructor with an
explicit base URL and WS3 per-run token, one method per registry operation,
and typed errors (FR-802) instead of parsed-response unions."""

from __future__ import annotations

from typing import Any, TypeVar

from jiv_client.api.bootstrap.init import sync_detailed as _init_detailed
from jiv_client.api.verbs.admit import sync_detailed as _admit_detailed
from jiv_client.api.verbs.adopt import sync_detailed as _adopt_detailed
from jiv_client.api.verbs.claim import sync_detailed as _claim_detailed
from jiv_client.api.verbs.compare import sync_detailed as _compare_detailed
from jiv_client.api.verbs.intend import sync_detailed as _intend_detailed
from jiv_client.api.verbs.revoke import sync_detailed as _revoke_detailed
from jiv_client.api.verbs.verify import sync_detailed as _verify_detailed
from jiv_client.api.verbs.why import sync_detailed as _why_detailed
from jiv_client.client import AuthenticatedClient, Client
from jiv_client.models.admit_in import AdmitIn
from jiv_client.models.admit_out import AdmitOut
from jiv_client.models.adopt_in import AdoptIn
from jiv_client.models.adopt_out import AdoptOut
from jiv_client.models.claim_in import ClaimIn
from jiv_client.models.claim_out import ClaimOut
from jiv_client.models.compare_in import CompareIn
from jiv_client.models.compare_out import CompareOut
from jiv_client.models.error import Error
from jiv_client.models.init_in import InitIn
from jiv_client.models.init_out import InitOut
from jiv_client.models.intend_in import IntendIn
from jiv_client.models.intend_out import IntendOut
from jiv_client.models.revoke_in import RevokeIn
from jiv_client.models.revoke_out import RevokeOut
from jiv_client.models.verify_in import VerifyIn
from jiv_client.models.verify_out import VerifyOut
from jiv_client.models.why_in import WhyIn
from jiv_client.models.why_out import WhyOut
from jiv_client.types import UNSET, Response

from .errors import JivApiError

_Body = TypeVar("_Body")


def _body(value: Any, model_cls: type[_Body]) -> _Body:
    """Accept a model instance, a plain dict, or None (all fields unset)."""
    if value is None:
        return model_cls()
    if isinstance(value, model_cls):
        return value
    return model_cls.from_dict(value)  # type: ignore[attr-defined]


def _opt(value: int | None) -> Any:
    """Map a Python None option onto the generated client's UNSET sentinel."""
    return UNSET if value is None else value


def _unset(value: Any) -> Any:
    return None if isinstance(value, UNSET.__class__) or value is UNSET else value


def _unwrap(response: Response[Any]) -> Any:
    """Raise JivApiError on the registry's Error shape; return the parsed body otherwise.

    The generated client parses non-2xx responses into the contract's Error
    model (the `default` response every operation carries), so an Error
    instance is exactly "the ledger refused with a named error".
    """
    parsed = response.parsed
    if isinstance(parsed, Error):
        raise JivApiError(
            code=parsed.code,
            message=parsed.message,
            what_failed=_unset(parsed.what_failed),
            why=_unset(parsed.why),
            example=_unset(parsed.example),
            details=_unset(parsed.details),
            status=int(response.status_code),
        )
    return parsed


class JivClient:
    """Typed client over the jiv ledger HTTP API (nine operations, Article VI)."""

    def __init__(self, base_url: str, token: str | None = None, timeout: float | None = None) -> None:
        """token is a jiv-minted per-run agent token (contracts/identity/tokens.md),
        sent as `Authorization: Bearer`. Omit it for the unauthenticated init bootstrap."""
        if token is not None:
            self._client: Client | AuthenticatedClient = AuthenticatedClient(
                base_url=base_url, token=token, timeout=timeout
            )
        else:
            self._client = Client(base_url=base_url, timeout=timeout)

    def close(self) -> None:
        """Release the underlying HTTP connection pools."""
        self._client.get_httpx_client().close()

    def __enter__(self) -> JivClient:
        return self

    def __exit__(self, *_: object) -> None:
        self.close()

    # -- bootstrap (not a verb, Article X) --------------------------------

    def init(self, body: InitIn | dict[str, Any] | None = None) -> InitOut:
        """Bootstrap .jiv/ in a repository; requires no bearer credential."""
        return _unwrap(_init_detailed(client=self._client, body=_body(body, InitIn)))

    # -- the eight verbs (Article X) --------------------------------------

    def intend(self, body: IntendIn | dict[str, Any], budget: int | None = None) -> IntendOut:
        """Register a goal and footprint; receive advice (FR-101..105, D-26 lease actions)."""
        return _unwrap(_intend_detailed(client=self._client, body=_body(body, IntendIn), budget=_opt(budget)))

    def adopt(self, body: AdoptIn | dict[str, Any], budget: int | None = None) -> AdoptOut:
        """Attach a host attempt to an intent (FR-201, FR-205, FR-206)."""
        return _unwrap(_adopt_detailed(client=self._client, body=_body(body, AdoptIn), budget=_opt(budget)))

    def claim(self, body: ClaimIn | dict[str, Any], budget: int | None = None) -> ClaimOut:
        """Turn an adopted attempt's tree into a signed claim (FR-301, FR-303..306)."""
        return _unwrap(_claim_detailed(client=self._client, body=_body(body, ClaimIn), budget=_opt(budget)))

    def verify(
        self,
        body: VerifyIn | dict[str, Any],
        budget: int | None = None,
        page: int | None = None,
        per_page: int | None = None,
    ) -> VerifyOut:
        """Run or reuse the policy's required checks and record receipts (FR-401..406)."""
        return _unwrap(
            _verify_detailed(
                client=self._client,
                body=_body(body, VerifyIn),
                budget=_opt(budget),
                page=_opt(page),
                per_page=_opt(per_page),
            )
        )

    def compare(
        self,
        body: CompareIn | dict[str, Any],
        budget: int | None = None,
        page: int | None = None,
        per_page: int | None = None,
    ) -> CompareOut:
        """Compare sibling claims (FR-704, T-51 stub: E_NOT_IMPLEMENTED)."""
        return _unwrap(
            _compare_detailed(
                client=self._client,
                body=_body(body, CompareIn),
                budget=_opt(budget),
                page=_opt(page),
                per_page=_opt(per_page),
            )
        )

    def admit(self, body: AdmitIn | dict[str, Any], budget: int | None = None) -> AdmitOut:
        """Evaluate the policy tier over a claim's receipts (FR-503, FR-504, FR-506..508)."""
        return _unwrap(_admit_detailed(client=self._client, body=_body(body, AdmitIn), budget=_opt(budget)))

    def revoke(self, body: RevokeIn | dict[str, Any], budget: int | None = None) -> RevokeOut:
        """Reverse an admitted claim via a revert claim (FR-601..603, T-52 stub: E_NOT_IMPLEMENTED)."""
        return _unwrap(_revoke_detailed(client=self._client, body=_body(body, RevokeIn), budget=_opt(budget)))

    def why(self, body: WhyIn | dict[str, Any] | None = None, budget: int | None = None) -> WhyOut:
        """Trace a path, commit or claim to its provenance chain (FR-701..703)."""
        return _unwrap(_why_detailed(client=self._client, body=_body(body, WhyIn), budget=_opt(budget)))
