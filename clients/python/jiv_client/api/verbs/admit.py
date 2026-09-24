# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from http import HTTPStatus
from typing import Any

import httpx

from ...client import AuthenticatedClient, Client
from ...models.admit_in import AdmitIn
from ...models.admit_out import AdmitOut
from ...models.error import Error
from ...types import UNSET, Response, Unset


def _get_kwargs(
    *,
    body: AdmitIn,
    budget: int | Unset = UNSET,
) -> dict[str, Any]:
    headers: dict[str, Any] = {}

    params: dict[str, Any] = {}

    params["budget"] = budget

    params = {k: v for k, v in params.items() if v is not UNSET and v is not None}

    _kwargs: dict[str, Any] = {
        "method": "post",
        "url": "/v0/admit",
        "params": params,
    }

    _kwargs["json"] = body.to_dict()

    headers["Content-Type"] = "application/json"

    _kwargs["headers"] = headers
    return _kwargs


def _parse_response(
    *, client: AuthenticatedClient | Client, response: httpx.Response
) -> AdmitOut | Error:
    if response.status_code == 200:
        response_200 = AdmitOut.from_dict(response.json())

        return response_200

    response_default = Error.from_dict(response.json())

    return response_default


def _build_response(
    *, client: AuthenticatedClient | Client, response: httpx.Response
) -> Response[AdmitOut | Error]:
    return Response(
        status_code=HTTPStatus(response.status_code),
        content=response.content,
        headers=response.headers,
        parsed=_parse_response(client=client, response=response),
    )


def sync_detailed(
    *,
    client: AuthenticatedClient | Client,
    body: AdmitIn,
    budget: int | Unset = UNSET,
) -> Response[AdmitOut | Error]:
    """Evaluate the policy tier over a claim's receipts and, in local mode, fast-forward the durable line
    to the stamped commit.

     FR-503, FR-504, FR-506..508. The decision core is evaluate(): decision, unmet, satisfied_by, route.
    policy is always adjacent to the verdict (Article III) and `text` carries the FR-508 wording
    (`admitted under policy <name>@<version> ...`); an expired-evidence receipt reads `pass; evidence
    expired` and does not satisfy (D-23). mode is the D-07 enum forge|local|hosted; only local is
    produced in this build (forge is T-41/T-43). Staleness is E_STALE when the claim's base is not the
    durable line's tree (FR-504, C-5); siblings of an admitted claim are lost (FR-507, D-24). CLI exit
    codes: 0 admit, 3 deny, 4 route.

    Args:
        budget (int | Unset):
        body (AdmitIn): Flags of `jiv admit` (cmd/jiv/main.go verbFlags).

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[AdmitOut | Error]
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
    body: AdmitIn,
    budget: int | Unset = UNSET,
) -> AdmitOut | Error | None:
    """Evaluate the policy tier over a claim's receipts and, in local mode, fast-forward the durable line
    to the stamped commit.

     FR-503, FR-504, FR-506..508. The decision core is evaluate(): decision, unmet, satisfied_by, route.
    policy is always adjacent to the verdict (Article III) and `text` carries the FR-508 wording
    (`admitted under policy <name>@<version> ...`); an expired-evidence receipt reads `pass; evidence
    expired` and does not satisfy (D-23). mode is the D-07 enum forge|local|hosted; only local is
    produced in this build (forge is T-41/T-43). Staleness is E_STALE when the claim's base is not the
    durable line's tree (FR-504, C-5); siblings of an admitted claim are lost (FR-507, D-24). CLI exit
    codes: 0 admit, 3 deny, 4 route.

    Args:
        budget (int | Unset):
        body (AdmitIn): Flags of `jiv admit` (cmd/jiv/main.go verbFlags).

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        AdmitOut | Error
    """

    return sync_detailed(
        client=client,
        body=body,
        budget=budget,
    ).parsed


async def asyncio_detailed(
    *,
    client: AuthenticatedClient | Client,
    body: AdmitIn,
    budget: int | Unset = UNSET,
) -> Response[AdmitOut | Error]:
    """Evaluate the policy tier over a claim's receipts and, in local mode, fast-forward the durable line
    to the stamped commit.

     FR-503, FR-504, FR-506..508. The decision core is evaluate(): decision, unmet, satisfied_by, route.
    policy is always adjacent to the verdict (Article III) and `text` carries the FR-508 wording
    (`admitted under policy <name>@<version> ...`); an expired-evidence receipt reads `pass; evidence
    expired` and does not satisfy (D-23). mode is the D-07 enum forge|local|hosted; only local is
    produced in this build (forge is T-41/T-43). Staleness is E_STALE when the claim's base is not the
    durable line's tree (FR-504, C-5); siblings of an admitted claim are lost (FR-507, D-24). CLI exit
    codes: 0 admit, 3 deny, 4 route.

    Args:
        budget (int | Unset):
        body (AdmitIn): Flags of `jiv admit` (cmd/jiv/main.go verbFlags).

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[AdmitOut | Error]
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
    body: AdmitIn,
    budget: int | Unset = UNSET,
) -> AdmitOut | Error | None:
    """Evaluate the policy tier over a claim's receipts and, in local mode, fast-forward the durable line
    to the stamped commit.

     FR-503, FR-504, FR-506..508. The decision core is evaluate(): decision, unmet, satisfied_by, route.
    policy is always adjacent to the verdict (Article III) and `text` carries the FR-508 wording
    (`admitted under policy <name>@<version> ...`); an expired-evidence receipt reads `pass; evidence
    expired` and does not satisfy (D-23). mode is the D-07 enum forge|local|hosted; only local is
    produced in this build (forge is T-41/T-43). Staleness is E_STALE when the claim's base is not the
    durable line's tree (FR-504, C-5); siblings of an admitted claim are lost (FR-507, D-24). CLI exit
    codes: 0 admit, 3 deny, 4 route.

    Args:
        budget (int | Unset):
        body (AdmitIn): Flags of `jiv admit` (cmd/jiv/main.go verbFlags).

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        AdmitOut | Error
    """

    return (
        await asyncio_detailed(
            client=client,
            body=body,
            budget=budget,
        )
    ).parsed
