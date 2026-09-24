# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from http import HTTPStatus
from typing import Any

import httpx

from ...client import AuthenticatedClient, Client
from ...models.compare_in import CompareIn
from ...models.compare_out import CompareOut
from ...models.error import Error
from ...types import UNSET, Response, Unset


def _get_kwargs(
    *,
    body: CompareIn,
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
        "url": "/v0/compare",
        "params": params,
    }

    _kwargs["json"] = body.to_dict()

    headers["Content-Type"] = "application/json"

    _kwargs["headers"] = headers
    return _kwargs


def _parse_response(
    *, client: AuthenticatedClient | Client, response: httpx.Response
) -> CompareOut | Error:
    if response.status_code == 200:
        response_200 = CompareOut.from_dict(response.json())

        return response_200

    response_default = Error.from_dict(response.json())

    return response_default


def _build_response(
    *, client: AuthenticatedClient | Client, response: httpx.Response
) -> Response[CompareOut | Error]:
    return Response(
        status_code=HTTPStatus(response.status_code),
        content=response.content,
        headers=response.headers,
        parsed=_parse_response(client=client, response=response),
    )


def sync_detailed(
    *,
    client: AuthenticatedClient | Client,
    body: CompareIn,
    budget: int | Unset = UNSET,
    page: int | Unset = 0,
    per_page: int | Unset = 100,
) -> Response[CompareOut | Error]:
    """Compare sibling claims by changed paths, receipt states, cost and rationale (assertion).

     FR-704 (task T-51). Stub in this build: every call fails with E_NOT_IMPLEMENTED naming T-51; the
    response schema below is the declared shape it will produce. `entity` requests entity-level diffs
    where a language adapter exists.

    Args:
        budget (int | Unset):
        page (int | Unset):  Default: 0.
        per_page (int | Unset):  Default: 100.
        body (CompareIn): Flags of `jiv compare` (cmd/jiv/main.go verbFlags).

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[CompareOut | Error]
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
    body: CompareIn,
    budget: int | Unset = UNSET,
    page: int | Unset = 0,
    per_page: int | Unset = 100,
) -> CompareOut | Error | None:
    """Compare sibling claims by changed paths, receipt states, cost and rationale (assertion).

     FR-704 (task T-51). Stub in this build: every call fails with E_NOT_IMPLEMENTED naming T-51; the
    response schema below is the declared shape it will produce. `entity` requests entity-level diffs
    where a language adapter exists.

    Args:
        budget (int | Unset):
        page (int | Unset):  Default: 0.
        per_page (int | Unset):  Default: 100.
        body (CompareIn): Flags of `jiv compare` (cmd/jiv/main.go verbFlags).

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        CompareOut | Error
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
    body: CompareIn,
    budget: int | Unset = UNSET,
    page: int | Unset = 0,
    per_page: int | Unset = 100,
) -> Response[CompareOut | Error]:
    """Compare sibling claims by changed paths, receipt states, cost and rationale (assertion).

     FR-704 (task T-51). Stub in this build: every call fails with E_NOT_IMPLEMENTED naming T-51; the
    response schema below is the declared shape it will produce. `entity` requests entity-level diffs
    where a language adapter exists.

    Args:
        budget (int | Unset):
        page (int | Unset):  Default: 0.
        per_page (int | Unset):  Default: 100.
        body (CompareIn): Flags of `jiv compare` (cmd/jiv/main.go verbFlags).

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[CompareOut | Error]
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
    body: CompareIn,
    budget: int | Unset = UNSET,
    page: int | Unset = 0,
    per_page: int | Unset = 100,
) -> CompareOut | Error | None:
    """Compare sibling claims by changed paths, receipt states, cost and rationale (assertion).

     FR-704 (task T-51). Stub in this build: every call fails with E_NOT_IMPLEMENTED naming T-51; the
    response schema below is the declared shape it will produce. `entity` requests entity-level diffs
    where a language adapter exists.

    Args:
        budget (int | Unset):
        page (int | Unset):  Default: 0.
        per_page (int | Unset):  Default: 100.
        body (CompareIn): Flags of `jiv compare` (cmd/jiv/main.go verbFlags).

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        CompareOut | Error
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
