# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from http import HTTPStatus
from typing import Any

import httpx

from ...client import AuthenticatedClient, Client
from ...models.error import Error
from ...models.why_in import WhyIn
from ...models.why_out import WhyOut
from ...types import UNSET, Response, Unset


def _get_kwargs(
    *,
    body: WhyIn,
    budget: int | Unset = UNSET,
) -> dict[str, Any]:
    headers: dict[str, Any] = {}

    params: dict[str, Any] = {}

    params["budget"] = budget

    params = {k: v for k, v in params.items() if v is not UNSET and v is not None}

    _kwargs: dict[str, Any] = {
        "method": "post",
        "url": "/v0/why",
        "params": params,
    }

    _kwargs["json"] = body.to_dict()

    headers["Content-Type"] = "application/json"

    _kwargs["headers"] = headers
    return _kwargs


def _parse_response(
    *, client: AuthenticatedClient | Client, response: httpx.Response
) -> Error | WhyOut:
    if response.status_code == 200:
        response_200 = WhyOut.from_dict(response.json())

        return response_200

    response_default = Error.from_dict(response.json())

    return response_default


def _build_response(
    *, client: AuthenticatedClient | Client, response: httpx.Response
) -> Response[Error | WhyOut]:
    return Response(
        status_code=HTTPStatus(response.status_code),
        content=response.content,
        headers=response.headers,
        parsed=_parse_response(client=client, response=response),
    )


def sync_detailed(
    *,
    client: AuthenticatedClient | Client,
    body: WhyIn,
    budget: int | Unset = UNSET,
) -> Response[Error | WhyOut]:
    """Trace a path:line, commit or claim to its admission, claim, intent, receipts, siblings and any
    revocation.

     FR-701..703. `record: "none"` for a target with no record; `{"record": "none", why: ...}`. Every
    node visited is checked against the caller; unauthorized nodes render as redacted stubs with the
    chain shape preserved (FR-703; redaction is T-50 remainder). Every query appends an AuditEntry node,
    reported in `audit`.

    Args:
        budget (int | Unset):
        body (WhyIn): Flags of `jiv why` (cmd/jiv/main.go verbFlags).

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[Error | WhyOut]
    """

    kwargs = _get_kwargs(
        body=body,
        budget=budget,
    )

    response = client.get_httpx_client().request(
        **kwargs,
    )

    return _build_response(client=client, response=response)


def sync(
    *,
    client: AuthenticatedClient | Client,
    body: WhyIn,
    budget: int | Unset = UNSET,
) -> Error | WhyOut | None:
    """Trace a path:line, commit or claim to its admission, claim, intent, receipts, siblings and any
    revocation.

     FR-701..703. `record: "none"` for a target with no record; `{"record": "none", why: ...}`. Every
    node visited is checked against the caller; unauthorized nodes render as redacted stubs with the
    chain shape preserved (FR-703; redaction is T-50 remainder). Every query appends an AuditEntry node,
    reported in `audit`.

    Args:
        budget (int | Unset):
        body (WhyIn): Flags of `jiv why` (cmd/jiv/main.go verbFlags).

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Error | WhyOut
    """

    return sync_detailed(
        client=client,
        body=body,
        budget=budget,
    ).parsed


async def asyncio_detailed(
    *,
    client: AuthenticatedClient | Client,
    body: WhyIn,
    budget: int | Unset = UNSET,
) -> Response[Error | WhyOut]:
    """Trace a path:line, commit or claim to its admission, claim, intent, receipts, siblings and any
    revocation.

     FR-701..703. `record: "none"` for a target with no record; `{"record": "none", why: ...}`. Every
    node visited is checked against the caller; unauthorized nodes render as redacted stubs with the
    chain shape preserved (FR-703; redaction is T-50 remainder). Every query appends an AuditEntry node,
    reported in `audit`.

    Args:
        budget (int | Unset):
        body (WhyIn): Flags of `jiv why` (cmd/jiv/main.go verbFlags).

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[Error | WhyOut]
    """

    kwargs = _get_kwargs(
        body=body,
        budget=budget,
    )

    response = await client.get_async_httpx_client().request(**kwargs)

    return _build_response(client=client, response=response)


async def asyncio(
    *,
    client: AuthenticatedClient | Client,
    body: WhyIn,
    budget: int | Unset = UNSET,
) -> Error | WhyOut | None:
    """Trace a path:line, commit or claim to its admission, claim, intent, receipts, siblings and any
    revocation.

     FR-701..703. `record: "none"` for a target with no record; `{"record": "none", why: ...}`. Every
    node visited is checked against the caller; unauthorized nodes render as redacted stubs with the
    chain shape preserved (FR-703; redaction is T-50 remainder). Every query appends an AuditEntry node,
    reported in `audit`.

    Args:
        budget (int | Unset):
        body (WhyIn): Flags of `jiv why` (cmd/jiv/main.go verbFlags).

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Error | WhyOut
    """

    return (
        await asyncio_detailed(
            client=client,
            body=body,
            budget=budget,
        )
    ).parsed
