# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from http import HTTPStatus
from typing import Any

import httpx

from ...client import AuthenticatedClient, Client
from ...models.error import Error
from ...models.verify_in import VerifyIn
from ...models.verify_out import VerifyOut
from ...types import UNSET, Response, Unset


def _get_kwargs(
    *,
    body: VerifyIn,
    budget: int | Unset = UNSET,
    page: int | Unset = 0,
    per_page: int | Unset = 100,
) -> dict[str, Any]:
    headers: dict[str, Any] = {}

    params: dict[str, Any] = {}

    params["budget"] = budget

    params["page"] = page

    params["per_page"] = per_page

    params = {k: v for k, v in params.items() if v is not UNSET and v is not None}

    _kwargs: dict[str, Any] = {
        "method": "post",
        "url": "/v0/verify",
        "params": params,
    }

    _kwargs["json"] = body.to_dict()

    headers["Content-Type"] = "application/json"

    _kwargs["headers"] = headers
    return _kwargs


def _parse_response(
    *, client: AuthenticatedClient | Client, response: httpx.Response
) -> Error | VerifyOut:
    if response.status_code == 200:
        response_200 = VerifyOut.from_dict(response.json())

        return response_200

    response_default = Error.from_dict(response.json())

    return response_default


def _build_response(
    *, client: AuthenticatedClient | Client, response: httpx.Response
) -> Response[Error | VerifyOut]:
    return Response(
        status_code=HTTPStatus(response.status_code),
        content=response.content,
        headers=response.headers,
        parsed=_parse_response(client=client, response=response),
    )


def sync_detailed(
    *,
    client: AuthenticatedClient | Client,
    body: VerifyIn,
    budget: int | Unset = UNSET,
    page: int | Unset = 0,
    per_page: int | Unset = 100,
) -> Response[Error | VerifyOut]:
    """Run or reuse the policy's required checks for one or more claims and record signed receipts.

     FR-401..406. Runs the tier's required checks; receipts are signed by the verifier, never the core.
    Memoized executions are reused by memo key (FR-402 as decided D-22 — the verifier still signs a
    fresh receipt; `memo_hits` counts reuse). Inconclusive checks retry up to retry.max_inconclusive
    (FR-405). `checks` limits to a subset of check ids.

    Args:
        budget (int | Unset):
        page (int | Unset):  Default: 0.
        per_page (int | Unset):  Default: 100.
        body (VerifyIn): Flags of `jiv verify` (cmd/jiv/main.go verbFlags).

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[Error | VerifyOut]
    """

    kwargs = _get_kwargs(
        body=body,
        budget=budget,
        page=page,
        per_page=per_page,
    )

    response = client.get_httpx_client().request(
        **kwargs,
    )

    return _build_response(client=client, response=response)


def sync(
    *,
    client: AuthenticatedClient | Client,
    body: VerifyIn,
    budget: int | Unset = UNSET,
    page: int | Unset = 0,
    per_page: int | Unset = 100,
) -> Error | VerifyOut | None:
    """Run or reuse the policy's required checks for one or more claims and record signed receipts.

     FR-401..406. Runs the tier's required checks; receipts are signed by the verifier, never the core.
    Memoized executions are reused by memo key (FR-402 as decided D-22 — the verifier still signs a
    fresh receipt; `memo_hits` counts reuse). Inconclusive checks retry up to retry.max_inconclusive
    (FR-405). `checks` limits to a subset of check ids.

    Args:
        budget (int | Unset):
        page (int | Unset):  Default: 0.
        per_page (int | Unset):  Default: 100.
        body (VerifyIn): Flags of `jiv verify` (cmd/jiv/main.go verbFlags).

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Error | VerifyOut
    """

    return sync_detailed(
        client=client,
        body=body,
        budget=budget,
        page=page,
        per_page=per_page,
    ).parsed


async def asyncio_detailed(
    *,
    client: AuthenticatedClient | Client,
    body: VerifyIn,
    budget: int | Unset = UNSET,
    page: int | Unset = 0,
    per_page: int | Unset = 100,
) -> Response[Error | VerifyOut]:
    """Run or reuse the policy's required checks for one or more claims and record signed receipts.

     FR-401..406. Runs the tier's required checks; receipts are signed by the verifier, never the core.
    Memoized executions are reused by memo key (FR-402 as decided D-22 — the verifier still signs a
    fresh receipt; `memo_hits` counts reuse). Inconclusive checks retry up to retry.max_inconclusive
    (FR-405). `checks` limits to a subset of check ids.

    Args:
        budget (int | Unset):
        page (int | Unset):  Default: 0.
        per_page (int | Unset):  Default: 100.
        body (VerifyIn): Flags of `jiv verify` (cmd/jiv/main.go verbFlags).

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[Error | VerifyOut]
    """

    kwargs = _get_kwargs(
        body=body,
        budget=budget,
        page=page,
        per_page=per_page,
    )

    response = await client.get_async_httpx_client().request(**kwargs)

    return _build_response(client=client, response=response)


async def asyncio(
    *,
    client: AuthenticatedClient | Client,
    body: VerifyIn,
    budget: int | Unset = UNSET,
    page: int | Unset = 0,
    per_page: int | Unset = 100,
) -> Error | VerifyOut | None:
    """Run or reuse the policy's required checks for one or more claims and record signed receipts.

     FR-401..406. Runs the tier's required checks; receipts are signed by the verifier, never the core.
    Memoized executions are reused by memo key (FR-402 as decided D-22 — the verifier still signs a
    fresh receipt; `memo_hits` counts reuse). Inconclusive checks retry up to retry.max_inconclusive
    (FR-405). `checks` limits to a subset of check ids.

    Args:
        budget (int | Unset):
        page (int | Unset):  Default: 0.
        per_page (int | Unset):  Default: 100.
        body (VerifyIn): Flags of `jiv verify` (cmd/jiv/main.go verbFlags).

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Error | VerifyOut
    """

    return (
        await asyncio_detailed(
            client=client,
            body=body,
            budget=budget,
            page=page,
            per_page=per_page,
        )
    ).parsed
