# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, Self, TypeVar, cast

from attrs import define as _attrs_define

from ..types import UNSET, Unset

if TYPE_CHECKING:
    from ..models.gap_out import GapOut
    from ..models.receipt_out import ReceiptOut


T = TypeVar("T", bound="ClaimVerification")


@_attrs_define
class ClaimVerification:
    """
    Attributes:
        claim (str):
        tier (str):
        required (list[str]):
        receipts (list[ReceiptOut]):
        memo_hits (int): Receipts freshly signed over memoized executions (D-22).
        gaps (list[GapOut]):
        state (str):
        gaps_empty_because (str | Unset):
    """

    claim: str
    tier: str
    required: list[str]
    receipts: list[ReceiptOut]
    memo_hits: int
    gaps: list[GapOut]
    state: str
    gaps_empty_because: str | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        claim = self.claim

        tier = self.tier

        required = self.required

        receipts = []
        for receipts_item_data in self.receipts:
            receipts_item = receipts_item_data.to_dict()
            receipts.append(receipts_item)

        memo_hits = self.memo_hits

        gaps = []
        for gaps_item_data in self.gaps:
            gaps_item = gaps_item_data.to_dict()
            gaps.append(gaps_item)

        state = self.state

        gaps_empty_because = self.gaps_empty_because

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "claim": claim,
                "tier": tier,
                "required": required,
                "receipts": receipts,
                "memo_hits": memo_hits,
                "gaps": gaps,
                "state": state,
            }
        )
        if gaps_empty_because is not UNSET:
            field_dict["gaps_empty_because"] = gaps_empty_because

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        from ..models.gap_out import GapOut
        from ..models.receipt_out import ReceiptOut

        d = dict(src_dict)
        claim = d.pop("claim")

        tier = d.pop("tier")

        required = cast(list[str], d.pop("required"))

        receipts = []
        _receipts = d.pop("receipts")
        for receipts_item_data in _receipts:
            receipts_item = ReceiptOut.from_dict(receipts_item_data)

            receipts.append(receipts_item)

        memo_hits = d.pop("memo_hits")

        gaps = []
        _gaps = d.pop("gaps")
        for gaps_item_data in _gaps:
            gaps_item = GapOut.from_dict(gaps_item_data)

            gaps.append(gaps_item)

        state = d.pop("state")

        gaps_empty_because = d.pop("gaps_empty_because", UNSET)

        claim_verification = cls(
            claim=claim,
            tier=tier,
            required=required,
            receipts=receipts,
            memo_hits=memo_hits,
            gaps=gaps,
            state=state,
            gaps_empty_because=gaps_empty_because,
        )

        return claim_verification
