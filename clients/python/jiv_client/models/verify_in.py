# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import Any, Self, TypeVar, cast

from attrs import define as _attrs_define

from ..types import UNSET, Unset

T = TypeVar("T", bound="VerifyIn")


@_attrs_define
class VerifyIn:
    """Flags of `jiv verify` (cmd/jiv/main.go verbFlags).

    Attributes:
        claims (list[str] | Unset):
        checks (list[str] | Unset):
        wait (bool | Unset):
        timeout (str | Unset):
    """

    claims: list[str] | Unset = UNSET
    checks: list[str] | Unset = UNSET
    wait: bool | Unset = UNSET
    timeout: str | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        claims: list[str] | Unset = UNSET
        if not isinstance(self.claims, Unset):
            claims = self.claims

        checks: list[str] | Unset = UNSET
        if not isinstance(self.checks, Unset):
            checks = self.checks

        wait = self.wait

        timeout = self.timeout

        field_dict: dict[str, Any] = {}

        field_dict.update({})
        if claims is not UNSET:
            field_dict["claims"] = claims
        if checks is not UNSET:
            field_dict["checks"] = checks
        if wait is not UNSET:
            field_dict["wait"] = wait
        if timeout is not UNSET:
            field_dict["timeout"] = timeout

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        d = dict(src_dict)
        claims = cast(list[str], d.pop("claims", UNSET))

        checks = cast(list[str], d.pop("checks", UNSET))

        wait = d.pop("wait", UNSET)

        timeout = d.pop("timeout", UNSET)

        verify_in = cls(
            claims=claims,
            checks=checks,
            wait=wait,
            timeout=timeout,
        )

        return verify_in
