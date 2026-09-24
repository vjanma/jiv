# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import Any, Self, TypeVar

from attrs import define as _attrs_define

from ..types import UNSET, Unset

T = TypeVar("T", bound="PolicyRef")


@_attrs_define
class PolicyRef:
    """How outputs name a policy (Article III: always adjacent to any verdict). internal/verbs/common.go PolicyRef; tier is
    absent from schemas/common-v0.json's policyRef def — a documented divergence, see contracts/README.md.

        Attributes:
            name (str):
            version (int):
            tier (str | Unset):
    """

    name: str
    version: int
    tier: str | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        name = self.name

        version = self.version

        tier = self.tier

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "name": name,
                "version": version,
            }
        )
        if tier is not UNSET:
            field_dict["tier"] = tier

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        d = dict(src_dict)
        name = d.pop("name")

        version = d.pop("version")

        tier = d.pop("tier", UNSET)

        policy_ref = cls(
            name=name,
            version=version,
            tier=tier,
        )

        return policy_ref
