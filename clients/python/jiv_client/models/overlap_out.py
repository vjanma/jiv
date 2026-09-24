# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import Any, Self, TypeVar, cast

from attrs import define as _attrs_define

from ..types import UNSET, Unset

T = TypeVar("T", bound="OverlapOut")


@_attrs_define
class OverlapOut:
    """
    Attributes:
        intent (str):
        goal (str):
        footprint (list[str]):
        principal (str):
        producers (list[str]):
        hosts (list[str]):
        age (str):
        via (str | Unset):
    """

    intent: str
    goal: str
    footprint: list[str]
    principal: str
    producers: list[str]
    hosts: list[str]
    age: str
    via: str | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        intent = self.intent

        goal = self.goal

        footprint = self.footprint

        principal = self.principal

        producers = self.producers

        hosts = self.hosts

        age = self.age

        via = self.via

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "intent": intent,
                "goal": goal,
                "footprint": footprint,
                "principal": principal,
                "producers": producers,
                "hosts": hosts,
                "age": age,
            }
        )
        if via is not UNSET:
            field_dict["via"] = via

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        d = dict(src_dict)
        intent = d.pop("intent")

        goal = d.pop("goal")

        footprint = cast(list[str], d.pop("footprint"))

        principal = d.pop("principal")

        producers = cast(list[str], d.pop("producers"))

        hosts = cast(list[str], d.pop("hosts"))

        age = d.pop("age")

        via = d.pop("via", UNSET)

        overlap_out = cls(
            intent=intent,
            goal=goal,
            footprint=footprint,
            principal=principal,
            producers=producers,
            hosts=hosts,
            age=age,
            via=via,
        )

        return overlap_out
