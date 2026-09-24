# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, Self, TypeVar, cast

from attrs import define as _attrs_define

from ..types import UNSET, Unset

if TYPE_CHECKING:
    from ..models.advice import Advice
    from ..models.intend_out_lease_action import IntendOutLeaseAction
    from ..models.lease_out import LeaseOut


T = TypeVar("T", bound="IntendOut")


@_attrs_define
class IntendOut:
    """
    Attributes:
        intent (str):
        goal (str):
        footprint (list[str]):
        external (list[str]):
        principal (str):
        state (str):
        created (str):
        advice (Advice): Advice returned by intend (internal/verbs/intend.go Advice).
        leases (list[LeaseOut]):
        parent (str | Unset):
        lease_action (IntendOutLeaseAction | Unset): Result of a renew/release/break lease action (D-26)
    """

    intent: str
    goal: str
    footprint: list[str]
    external: list[str]
    principal: str
    state: str
    created: str
    advice: Advice
    leases: list[LeaseOut]
    parent: str | Unset = UNSET
    lease_action: IntendOutLeaseAction | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        intent = self.intent

        goal = self.goal

        footprint = self.footprint

        external = self.external

        principal = self.principal

        state = self.state

        created = self.created

        advice = self.advice.to_dict()

        leases = []
        for leases_item_data in self.leases:
            leases_item = leases_item_data.to_dict()
            leases.append(leases_item)

        parent = self.parent

        lease_action: dict[str, Any] | Unset = UNSET
        if not isinstance(self.lease_action, Unset):
            lease_action = self.lease_action.to_dict()

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "intent": intent,
                "goal": goal,
                "footprint": footprint,
                "external": external,
                "principal": principal,
                "state": state,
                "created": created,
                "advice": advice,
                "leases": leases,
            }
        )
        if parent is not UNSET:
            field_dict["parent"] = parent
        if lease_action is not UNSET:
            field_dict["lease_action"] = lease_action

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        from ..models.advice import Advice
        from ..models.intend_out_lease_action import (
            IntendOutLeaseAction,
        )
        from ..models.lease_out import LeaseOut

        d = dict(src_dict)
        intent = d.pop("intent")

        goal = d.pop("goal")

        footprint = cast(list[str], d.pop("footprint"))

        external = cast(list[str], d.pop("external"))

        principal = d.pop("principal")

        state = d.pop("state")

        created = d.pop("created")

        advice = Advice.from_dict(d.pop("advice"))

        leases = []
        _leases = d.pop("leases")
        for leases_item_data in _leases:
            leases_item = LeaseOut.from_dict(leases_item_data)

            leases.append(leases_item)

        parent = d.pop("parent", UNSET)

        _lease_action = d.pop("lease_action", UNSET)
        lease_action: IntendOutLeaseAction | Unset
        if isinstance(_lease_action, Unset):
            lease_action = UNSET
        else:
            lease_action = IntendOutLeaseAction.from_dict(_lease_action)

        intend_out = cls(
            intent=intent,
            goal=goal,
            footprint=footprint,
            external=external,
            principal=principal,
            state=state,
            created=created,
            advice=advice,
            leases=leases,
            parent=parent,
            lease_action=lease_action,
        )

        return intend_out
