# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, Self, TypeVar

from attrs import define as _attrs_define

from ..types import UNSET, Unset

if TYPE_CHECKING:
    from ..models.history_out import HistoryOut
    from ..models.lease_need import LeaseNeed
    from ..models.overlap_out import OverlapOut
    from ..models.policy_ref import PolicyRef


T = TypeVar("T", bound="Advice")


@_attrs_define
class Advice:
    """Advice returned by intend (internal/verbs/intend.go Advice).

    Attributes:
        overlapping (list[OverlapOut]):
        history (list[HistoryOut]):
        tier (str):
        policy (PolicyRef): How outputs name a policy (Article III: always adjacent to any verdict).
            internal/verbs/common.go PolicyRef; tier is absent from schemas/common-v0.json's policyRef def — a documented
            divergence, see contracts/README.md.
        leases (list[LeaseNeed]):
        overlapping_empty_because (str | Unset):
        history_empty_because (str | Unset):
        leases_empty_because (str | Unset):
        parent_advice_included (bool | Unset):
    """

    overlapping: list[OverlapOut]
    history: list[HistoryOut]
    tier: str
    policy: PolicyRef
    leases: list[LeaseNeed]
    overlapping_empty_because: str | Unset = UNSET
    history_empty_because: str | Unset = UNSET
    leases_empty_because: str | Unset = UNSET
    parent_advice_included: bool | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        overlapping = []
        for overlapping_item_data in self.overlapping:
            overlapping_item = overlapping_item_data.to_dict()
            overlapping.append(overlapping_item)

        history = []
        for history_item_data in self.history:
            history_item = history_item_data.to_dict()
            history.append(history_item)

        tier = self.tier

        policy = self.policy.to_dict()

        leases = []
        for leases_item_data in self.leases:
            leases_item = leases_item_data.to_dict()
            leases.append(leases_item)

        overlapping_empty_because = self.overlapping_empty_because

        history_empty_because = self.history_empty_because

        leases_empty_because = self.leases_empty_because

        parent_advice_included = self.parent_advice_included

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "overlapping": overlapping,
                "history": history,
                "tier": tier,
                "policy": policy,
                "leases": leases,
            }
        )
        if overlapping_empty_because is not UNSET:
            field_dict["overlapping_empty_because"] = overlapping_empty_because
        if history_empty_because is not UNSET:
            field_dict["history_empty_because"] = history_empty_because
        if leases_empty_because is not UNSET:
            field_dict["leases_empty_because"] = leases_empty_because
        if parent_advice_included is not UNSET:
            field_dict["parent_advice_included"] = parent_advice_included

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        from ..models.history_out import HistoryOut
        from ..models.lease_need import LeaseNeed
        from ..models.overlap_out import OverlapOut
        from ..models.policy_ref import PolicyRef

        d = dict(src_dict)
        overlapping = []
        _overlapping = d.pop("overlapping")
        for overlapping_item_data in _overlapping:
            overlapping_item = OverlapOut.from_dict(overlapping_item_data)

            overlapping.append(overlapping_item)

        history = []
        _history = d.pop("history")
        for history_item_data in _history:
            history_item = HistoryOut.from_dict(history_item_data)

            history.append(history_item)

        tier = d.pop("tier")

        policy = PolicyRef.from_dict(d.pop("policy"))

        leases = []
        _leases = d.pop("leases")
        for leases_item_data in _leases:
            leases_item = LeaseNeed.from_dict(leases_item_data)

            leases.append(leases_item)

        overlapping_empty_because = d.pop("overlapping_empty_because", UNSET)

        history_empty_because = d.pop("history_empty_because", UNSET)

        leases_empty_because = d.pop("leases_empty_because", UNSET)

        parent_advice_included = d.pop("parent_advice_included", UNSET)

        advice = cls(
            overlapping=overlapping,
            history=history,
            tier=tier,
            policy=policy,
            leases=leases,
            overlapping_empty_because=overlapping_empty_because,
            history_empty_because=history_empty_because,
            leases_empty_because=leases_empty_because,
            parent_advice_included=parent_advice_included,
        )

        return advice
