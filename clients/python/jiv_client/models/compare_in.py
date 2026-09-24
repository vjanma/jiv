# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import Any, Self, TypeVar, cast

from attrs import define as _attrs_define

from ..types import UNSET, Unset

T = TypeVar("T", bound="CompareIn")


@_attrs_define
class CompareIn:
    """Flags of `jiv compare` (cmd/jiv/main.go verbFlags).

    Attributes:
        claims (list[str] | Unset):
        entity (bool | Unset):
    """

    claims: list[str] | Unset = UNSET
    entity: bool | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        claims: list[str] | Unset = UNSET
        if not isinstance(self.claims, Unset):
            claims = self.claims

        entity = self.entity

        field_dict: dict[str, Any] = {}

        field_dict.update({})
        if claims is not UNSET:
            field_dict["claims"] = claims
        if entity is not UNSET:
            field_dict["entity"] = entity

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        d = dict(src_dict)
        claims = cast(list[str], d.pop("claims", UNSET))

        entity = d.pop("entity", UNSET)

        compare_in = cls(
            claims=claims,
            entity=entity,
        )

        return compare_in
