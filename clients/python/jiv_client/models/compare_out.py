# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, Self, TypeVar

from attrs import define as _attrs_define

if TYPE_CHECKING:
    from ..models.compare_out_per_claim_item import CompareOutPerClaimItem


T = TypeVar("T", bound="CompareOut")


@_attrs_define
class CompareOut:
    """Declared output shape of compare (FR-704, T-51); per_claim entries are compared claim summaries. Not produced in
    this build.

        Attributes:
            per_claim (list[CompareOutPerClaimItem]):
    """

    per_claim: list[CompareOutPerClaimItem]

    def to_dict(self) -> dict[str, Any]:
        per_claim = []
        for per_claim_item_data in self.per_claim:
            per_claim_item = per_claim_item_data.to_dict()
            per_claim.append(per_claim_item)

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "per_claim": per_claim,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        from ..models.compare_out_per_claim_item import (
            CompareOutPerClaimItem,
        )

        d = dict(src_dict)
        per_claim = []
        _per_claim = d.pop("per_claim")
        for per_claim_item_data in _per_claim:
            per_claim_item = CompareOutPerClaimItem.from_dict(per_claim_item_data)

            per_claim.append(per_claim_item)

        compare_out = cls(
            per_claim=per_claim,
        )

        return compare_out
