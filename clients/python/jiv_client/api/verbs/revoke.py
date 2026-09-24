# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from http import HTTPStatus
from typing import Any

import httpx

from ...client import AuthenticatedClient, Client
from ...models.error import Error
from ...models.revoke_in import RevokeIn
from ...models.revoke_out import RevokeOut
from ...types import UNSET, Response, Unset


def _get_kwargs(
    *,
    body: RevokeIn,
    budget: int | Unset = UNSET,
) -> dict[str, Any]:
    headers: dict[str, Any] = {}

    params: dict[str, Any] = {}

    params["budget"] = budget

    params = {k: v for k, v in params.items() if v is not UNSET and v is not None}

    _kwargs: dict[str, Any] = {
        "method": "post",
        "url": "/v0/revoke",
        "params": params,
    }

    _kwargs["json"] = body.to_dict()

    headers["Content-Type"] = "application/json"

    _kwargs["headers"] = headers
    return _kwargs


def _parse_response(
    *, client: AuthenticatedClient | Client, response: httpx.Response
) -> Error | RevokeOut:
    if response.status_code == 200:
        response_200 = RevokeOut.from_dict(response.json())

        return response_200

    response_default = Error.from_dict(response.json())

    return response_default


def _build_response(
    *, client: AuthenticatedClient | Client, response: httpx.Response
) -> Response[Error | RevokeOut]:
    return Response(
        status_code=HTTPStatus(response.status_code),
        content=response.content,
        headers=response.headers,
        parsed=_parse_response(client=client, response=response),
    )


def sync_detailed(
    *,
    client: AuthenticatedClient | Client,
    body: RevokeIn,
    budget: int | Unset = UNSET,
) -> Response[Error | RevokeOut]:
    """Reverse an admitted claim through a revert claim under the same policy tier, with an honest scope
    report.

     FR-601..603 (task T-52). Stub in this build: every call fails with E_NOT_IMPLEMENTED naming T-52;
    the response schema below is the declared shape it will produce. The scope report separates covered
    paths, excluded paths and unknown_external_effects.

    Args:
        budget (int | Unset):
        body (RevokeIn): Flags of `jiv revoke` (cmd/jiv/main.go verbFlags).

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[Error | RevokeOut]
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
    body: RevokeIn,
    budget: int | Unset = UNSET,
) -> Error | RevokeOut | None:
    """Reverse an admitted claim through a revert claim under the same policy tier, with an honest scope
    report.

     FR-601..603 (task T-52). Stub in this build: every call fails with E_NOT_IMPLEMENTED naming T-52;
    the response schema below is the declared shape it will produce. The scope report separates covered
    paths, excluded paths and unknown_external_effects.

    Args:
        budget (int | Unset):
        body (RevokeIn): Flags of `jiv revoke` (cmd/jiv/main.go verbFlags).

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Error | RevokeOut
    """

    return sync_detailed(
        client=client,
        body=body,
        budget=budget,
    ).parsed


async def asyncio_detailed(
    *,
    client: AuthenticatedClient | Client,
    body: RevokeIn,
    budget: int | Unset = UNSET,
) -> Response[Error | RevokeOut]:
    """Reverse an admitted claim through a revert claim under the same policy tier, with an honest scope
    report.

     FR-601..603 (task T-52). Stub in this build: every call fails with E_NOT_IMPLEMENTED naming T-52;
    the response schema below is the declared shape it will produce. The scope report separates covered
    paths, excluded paths and unknown_external_effects.

    Args:
        budget (int | Unset):
        body (RevokeIn): Flags of `jiv revoke` (cmd/jiv/main.go verbFlags).

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[Error | RevokeOut]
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
    body: RevokeIn,
    budget: int | Unset = UNSET,
) -> Error | RevokeOut | None:
    """Reverse an admitted claim through a revert claim under the same policy tier, with an honest scope
    report.

     FR-601..603 (task T-52). Stub in this build: every call fails with E_NOT_IMPLEMENTED naming T-52;
    the response schema below is the declared shape it will produce. The scope report separates covered
    paths, excluded paths and unknown_external_effects.

    Args:
        budget (int | Unset):
        body (RevokeIn): Flags of `jiv revoke` (cmd/jiv/main.go verbFlags).

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Error | RevokeOut
    """

    return (
        await asyncio_detailed(
            client=client,
            body=body,
            budget=budget,
        )
    ).parsed
