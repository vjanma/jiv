# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from http import HTTPStatus
from typing import Any

import httpx

from ...client import AuthenticatedClient, Client
from ...models.error import Error
from ...models.intend_in import IntendIn
from ...models.intend_out import IntendOut
from ...types import UNSET, Response, Unset


def _get_kwargs(
    *,
    body: IntendIn,
    budget: int | Unset = UNSET,
) -> dict[str, Any]:
    headers: dict[str, Any] = {}

    params: dict[str, Any] = {}

    params["budget"] = budget

    params = {k: v for k, v in params.items() if v is not UNSET and v is not None}

    _kwargs: dict[str, Any] = {
        "method": "post",
        "url": "/v0/intend",
        "params": params,
    }

    _kwargs["json"] = body.to_dict()

    headers["Content-Type"] = "application/json"

    _kwargs["headers"] = headers
    return _kwargs


def _parse_response(
    *, client: AuthenticatedClient | Client, response: httpx.Response
) -> Error | IntendOut:
    if response.status_code == 200:
        response_200 = IntendOut.from_dict(response.json())

        return response_200

    response_default = Error.from_dict(response.json())

    return response_default


def _build_response(
    *, client: AuthenticatedClient | Client, response: httpx.Response
) -> Response[Error | IntendOut]:
    return Response(
        status_code=HTTPStatus(response.status_code),
        content=response.content,
        headers=response.headers,
        parsed=_parse_response(client=client, response=response),
    )


def sync_detailed(
    *,
    client: AuthenticatedClient | Client,
    body: IntendIn,
    budget: int | Unset = UNSET,
) -> Response[Error | IntendOut]:
    """Register a goal and footprint; receive advice on overlaps, history, tier and leases. Also renews,
    releases or breaks leases.

     FR-101..105. The goal plus footprint creates an intent; advice reports overlapping intents, claim
    history, the policy tier a change in the footprint will land in, and leases. With
    renew/release/break (D-26) no new intent is created — leases have no verb of their own.

    Args:
        budget (int | Unset):
        body (IntendIn): Flags of `jiv intend` (cmd/jiv/main.go verbFlags); every field is
            optional — lease actions (D-26) act on an existing intent.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[Error | IntendOut]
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
    body: IntendIn,
    budget: int | Unset = UNSET,
) -> Error | IntendOut | None:
    """Register a goal and footprint; receive advice on overlaps, history, tier and leases. Also renews,
    releases or breaks leases.

     FR-101..105. The goal plus footprint creates an intent; advice reports overlapping intents, claim
    history, the policy tier a change in the footprint will land in, and leases. With
    renew/release/break (D-26) no new intent is created — leases have no verb of their own.

    Args:
        budget (int | Unset):
        body (IntendIn): Flags of `jiv intend` (cmd/jiv/main.go verbFlags); every field is
            optional — lease actions (D-26) act on an existing intent.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Error | IntendOut
    """

    return sync_detailed(
        client=client,
        body=body,
        budget=budget,
    ).parsed


async def asyncio_detailed(
    *,
    client: AuthenticatedClient | Client,
    body: IntendIn,
    budget: int | Unset = UNSET,
) -> Response[Error | IntendOut]:
    """Register a goal and footprint; receive advice on overlaps, history, tier and leases. Also renews,
    releases or breaks leases.

     FR-101..105. The goal plus footprint creates an intent; advice reports overlapping intents, claim
    history, the policy tier a change in the footprint will land in, and leases. With
    renew/release/break (D-26) no new intent is created — leases have no verb of their own.

    Args:
        budget (int | Unset):
        body (IntendIn): Flags of `jiv intend` (cmd/jiv/main.go verbFlags); every field is
            optional — lease actions (D-26) act on an existing intent.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[Error | IntendOut]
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
    body: IntendIn,
    budget: int | Unset = UNSET,
) -> Error | IntendOut | None:
    """Register a goal and footprint; receive advice on overlaps, history, tier and leases. Also renews,
    releases or breaks leases.

     FR-101..105. The goal plus footprint creates an intent; advice reports overlapping intents, claim
    history, the policy tier a change in the footprint will land in, and leases. With
    renew/release/break (D-26) no new intent is created — leases have no verb of their own.

    Args:
        budget (int | Unset):
        body (IntendIn): Flags of `jiv intend` (cmd/jiv/main.go verbFlags); every field is
            optional — lease actions (D-26) act on an existing intent.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Error | IntendOut
    """

    return (
        await asyncio_detailed(
            client=client,
            body=body,
            budget=budget,
        )
    ).parsed
