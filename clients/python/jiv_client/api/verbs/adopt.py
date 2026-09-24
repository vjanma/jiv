# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from http import HTTPStatus
from typing import Any

import httpx

from ...client import AuthenticatedClient, Client
from ...models.adopt_in import AdoptIn
from ...models.adopt_out import AdoptOut
from ...models.error import Error
from ...types import UNSET, Response, Unset


def _get_kwargs(
    *,
    body: AdoptIn,
    budget: int | Unset = UNSET,
) -> dict[str, Any]:
    headers: dict[str, Any] = {}

    params: dict[str, Any] = {}

    params["budget"] = budget

    params = {k: v for k, v in params.items() if v is not UNSET and v is not None}

    _kwargs: dict[str, Any] = {
        "method": "post",
        "url": "/v0/adopt",
        "params": params,
    }

    _kwargs["json"] = body.to_dict()

    headers["Content-Type"] = "application/json"

    _kwargs["headers"] = headers
    return _kwargs


def _parse_response(
    *, client: AuthenticatedClient | Client, response: httpx.Response
) -> AdoptOut | Error:
    if response.status_code == 200:
        response_200 = AdoptOut.from_dict(response.json())

        return response_200

    response_default = Error.from_dict(response.json())

    return response_default


def _build_response(
    *, client: AuthenticatedClient | Client, response: httpx.Response
) -> Response[AdoptOut | Error]:
    return Response(
        status_code=HTTPStatus(response.status_code),
        content=response.content,
        headers=response.headers,
        parsed=_parse_response(client=client, response=response),
    )


def sync_detailed(
    *,
    client: AuthenticatedClient | Client,
    body: AdoptIn,
    budget: int | Unset = UNSET,
) -> Response[AdoptOut | Error]:
    """Attach an attempt that lives in a host (git worktree) to an intent; records base tree and producer.

     FR-201, FR-205, FR-206. Creates an attempt node for a host workspace. `from_claim` materializes an
    unexpired claim's candidate tree (T-53; E_TREE_EXPIRED when the ref is gone). A second producer on
    one attempt creates a child attempt with an immutable base (FR-206).

    Args:
        budget (int | Unset):
        body (AdoptIn): Flags of `jiv adopt` (cmd/jiv/main.go verbFlags).

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[AdoptOut | Error]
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
    body: AdoptIn,
    budget: int | Unset = UNSET,
) -> AdoptOut | Error | None:
    """Attach an attempt that lives in a host (git worktree) to an intent; records base tree and producer.

     FR-201, FR-205, FR-206. Creates an attempt node for a host workspace. `from_claim` materializes an
    unexpired claim's candidate tree (T-53; E_TREE_EXPIRED when the ref is gone). A second producer on
    one attempt creates a child attempt with an immutable base (FR-206).

    Args:
        budget (int | Unset):
        body (AdoptIn): Flags of `jiv adopt` (cmd/jiv/main.go verbFlags).

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        AdoptOut | Error
    """

    return sync_detailed(
        client=client,
        body=body,
        budget=budget,
    ).parsed


async def asyncio_detailed(
    *,
    client: AuthenticatedClient | Client,
    body: AdoptIn,
    budget: int | Unset = UNSET,
) -> Response[AdoptOut | Error]:
    """Attach an attempt that lives in a host (git worktree) to an intent; records base tree and producer.

     FR-201, FR-205, FR-206. Creates an attempt node for a host workspace. `from_claim` materializes an
    unexpired claim's candidate tree (T-53; E_TREE_EXPIRED when the ref is gone). A second producer on
    one attempt creates a child attempt with an immutable base (FR-206).

    Args:
        budget (int | Unset):
        body (AdoptIn): Flags of `jiv adopt` (cmd/jiv/main.go verbFlags).

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[AdoptOut | Error]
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
    body: AdoptIn,
    budget: int | Unset = UNSET,
) -> AdoptOut | Error | None:
    """Attach an attempt that lives in a host (git worktree) to an intent; records base tree and producer.

     FR-201, FR-205, FR-206. Creates an attempt node for a host workspace. `from_claim` materializes an
    unexpired claim's candidate tree (T-53; E_TREE_EXPIRED when the ref is gone). A second producer on
    one attempt creates a child attempt with an immutable base (FR-206).

    Args:
        budget (int | Unset):
        body (AdoptIn): Flags of `jiv adopt` (cmd/jiv/main.go verbFlags).

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        AdoptOut | Error
    """

    return (
        await asyncio_detailed(
            client=client,
            body=body,
            budget=budget,
        )
    ).parsed
