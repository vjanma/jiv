# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from http import HTTPStatus
from typing import Any

import httpx

from ...client import AuthenticatedClient, Client
from ...models.error import Error
from ...models.init_in import InitIn
from ...models.init_out import InitOut
from ...types import UNSET, Response, Unset


def _get_kwargs(
    *,
    body: InitIn | Unset = UNSET,
) -> dict[str, Any]:
    headers: dict[str, Any] = {}

    _kwargs: dict[str, Any] = {
        "method": "post",
        "url": "/v0/init",
    }

    if not isinstance(body, Unset):
        _kwargs["json"] = body.to_dict()

    headers["Content-Type"] = "application/json"

    _kwargs["headers"] = headers
    return _kwargs


def _parse_response(
    *, client: AuthenticatedClient | Client, response: httpx.Response
) -> Error | InitOut:
    if response.status_code == 200:
        response_200 = InitOut.from_dict(response.json())

        return response_200

    response_default = Error.from_dict(response.json())

    return response_default


def _build_response(
    *, client: AuthenticatedClient | Client, response: httpx.Response
) -> Response[Error | InitOut]:
    return Response(
        status_code=HTTPStatus(response.status_code),
        content=response.content,
        headers=response.headers,
        parsed=_parse_response(client=client, response=response),
    )


def sync_detailed(
    *,
    client: AuthenticatedClient | Client,
    body: InitIn | Unset = UNSET,
) -> Response[Error | InitOut]:
    """Bootstrap .jiv/ in a repository; init is not one of the eight verbs (Article X).

     Creates the ledger, keys and check runner configuration (FR-100). Flags mirror the CLI's `jiv init
    --principal --durable-ref --sign-policy` (D-25 signs the repository policy). Idempotent: re-running
    reports what already exists.

    Args:
        body (InitIn | Unset): Flags of `jiv init` (cmd/jiv/main.go runInit): principal, durable-
            ref, sign-policy, conformance.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[Error | InitOut]
    """

    kwargs = _get_kwargs(
        body=body,
    )

    response = client.get_httpx_client().request(
        **kwargs,
    )

    return _build_response(client=client, response=response)


def sync(
    *,
    client: AuthenticatedClient | Client,
    body: InitIn | Unset = UNSET,
) -> Error | InitOut | None:
    """Bootstrap .jiv/ in a repository; init is not one of the eight verbs (Article X).

     Creates the ledger, keys and check runner configuration (FR-100). Flags mirror the CLI's `jiv init
    --principal --durable-ref --sign-policy` (D-25 signs the repository policy). Idempotent: re-running
    reports what already exists.

    Args:
        body (InitIn | Unset): Flags of `jiv init` (cmd/jiv/main.go runInit): principal, durable-
            ref, sign-policy, conformance.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Error | InitOut
    """

    return sync_detailed(
        client=client,
        body=body,
    ).parsed


async def asyncio_detailed(
    *,
    client: AuthenticatedClient | Client,
    body: InitIn | Unset = UNSET,
) -> Response[Error | InitOut]:
    """Bootstrap .jiv/ in a repository; init is not one of the eight verbs (Article X).

     Creates the ledger, keys and check runner configuration (FR-100). Flags mirror the CLI's `jiv init
    --principal --durable-ref --sign-policy` (D-25 signs the repository policy). Idempotent: re-running
    reports what already exists.

    Args:
        body (InitIn | Unset): Flags of `jiv init` (cmd/jiv/main.go runInit): principal, durable-
            ref, sign-policy, conformance.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[Error | InitOut]
    """

    kwargs = _get_kwargs(
        body=body,
    )

    response = await client.get_async_httpx_client().request(**kwargs)

    return _build_response(client=client, response=response)


async def asyncio(
    *,
    client: AuthenticatedClient | Client,
    body: InitIn | Unset = UNSET,
) -> Error | InitOut | None:
    """Bootstrap .jiv/ in a repository; init is not one of the eight verbs (Article X).

     Creates the ledger, keys and check runner configuration (FR-100). Flags mirror the CLI's `jiv init
    --principal --durable-ref --sign-policy` (D-25 signs the repository policy). Idempotent: re-running
    reports what already exists.

    Args:
        body (InitIn | Unset): Flags of `jiv init` (cmd/jiv/main.go runInit): principal, durable-
            ref, sign-policy, conformance.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Error | InitOut
    """

    return (
        await asyncio_detailed(
            client=client,
            body=body,
        )
    ).parsed
