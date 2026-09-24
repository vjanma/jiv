# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import Any, Self, TypeVar

from attrs import define as _attrs_define

from ..types import UNSET, Unset

T = TypeVar("T", bound="RevokeIn")


@_attrs_define
class RevokeIn:
    """Flags of `jiv revoke` (cmd/jiv/main.go verbFlags).

    Attributes:
        claim (str | Unset):
        reason (str | Unset):
    """

    claim: str | Unset = UNSET
    reason: str | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        claim = self.claim

        reason = self.reason

        field_dict: dict[str, Any] = {}

        field_dict.update({})
        if claim is not UNSET:
            field_dict["claim"] = claim
        if reason is not UNSET:
            field_dict["reason"] = reason

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        d = dict(src_dict)
        claim = d.pop("claim", UNSET)

        reason = d.pop("reason", UNSET)

        revoke_in = cls(
            claim=claim,
            reason=reason,
        )

        return revoke_in
