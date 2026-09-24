# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, Self, TypeVar, cast

from attrs import define as _attrs_define

from ..types import UNSET, Unset

if TYPE_CHECKING:
    from ..models.intend_in_constraints import IntendInConstraints


T = TypeVar("T", bound="IntendIn")


@_attrs_define
class IntendIn:
    """Flags of `jiv intend` (cmd/jiv/main.go verbFlags); every field is optional — lease actions (D-26) act on an existing
    intent.

        Attributes:
            goal (str | Unset):
            footprint (list[str] | Unset):
            external (list[str] | Unset):
            parent (str | Unset):
            constraints (IntendInConstraints | Unset):
            lease (list[str] | Unset):
            renew (str | Unset):
            release (str | Unset):
            break_ (str | Unset):
            reason (str | Unset):
    """

    goal: str | Unset = UNSET
    footprint: list[str] | Unset = UNSET
    external: list[str] | Unset = UNSET
    parent: str | Unset = UNSET
    constraints: IntendInConstraints | Unset = UNSET
    lease: list[str] | Unset = UNSET
    renew: str | Unset = UNSET
    release: str | Unset = UNSET
    break_: str | Unset = UNSET
    reason: str | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        goal = self.goal

        footprint: list[str] | Unset = UNSET
        if not isinstance(self.footprint, Unset):
            footprint = self.footprint

        external: list[str] | Unset = UNSET
        if not isinstance(self.external, Unset):
            external = self.external

        parent = self.parent

        constraints: dict[str, Any] | Unset = UNSET
        if not isinstance(self.constraints, Unset):
            constraints = self.constraints.to_dict()

        lease: list[str] | Unset = UNSET
        if not isinstance(self.lease, Unset):
            lease = self.lease

        renew = self.renew

        release = self.release

        break_ = self.break_

        reason = self.reason

        field_dict: dict[str, Any] = {}

        field_dict.update({})
        if goal is not UNSET:
            field_dict["goal"] = goal
        if footprint is not UNSET:
            field_dict["footprint"] = footprint
        if external is not UNSET:
            field_dict["external"] = external
        if parent is not UNSET:
            field_dict["parent"] = parent
        if constraints is not UNSET:
            field_dict["constraints"] = constraints
        if lease is not UNSET:
            field_dict["lease"] = lease
        if renew is not UNSET:
            field_dict["renew"] = renew
        if release is not UNSET:
            field_dict["release"] = release
        if break_ is not UNSET:
            field_dict["break"] = break_
        if reason is not UNSET:
            field_dict["reason"] = reason

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        from ..models.intend_in_constraints import IntendInConstraints

        d = dict(src_dict)
        goal = d.pop("goal", UNSET)

        footprint = cast(list[str], d.pop("footprint", UNSET))

        external = cast(list[str], d.pop("external", UNSET))

        parent = d.pop("parent", UNSET)

        _constraints = d.pop("constraints", UNSET)
        constraints: IntendInConstraints | Unset
        if isinstance(_constraints, Unset):
            constraints = UNSET
        else:
            constraints = IntendInConstraints.from_dict(_constraints)

        lease = cast(list[str], d.pop("lease", UNSET))

        renew = d.pop("renew", UNSET)

        release = d.pop("release", UNSET)

        break_ = d.pop("break", UNSET)

        reason = d.pop("reason", UNSET)

        intend_in = cls(
            goal=goal,
            footprint=footprint,
            external=external,
            parent=parent,
            constraints=constraints,
            lease=lease,
            renew=renew,
            release=release,
            break_=break_,
            reason=reason,
        )

        return intend_in
