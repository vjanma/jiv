# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import Any, Self, TypeVar, cast

from attrs import define as _attrs_define

from ..types import UNSET, Unset

T = TypeVar("T", bound="IntentSummary")


@_attrs_define
class IntentSummary:
    """Intent summary in a why answer (internal/verbs/why.go IntentSummary).

    Attributes:
        intent (str):
        goal (str):
        footprint (list[str]):
        external (list[str]):
        principal (str):
        state (str):
        created (str):
        parent (str | Unset):
    """

    intent: str
    goal: str
    footprint: list[str]
    external: list[str]
    principal: str
    state: str
    created: str
    parent: str | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        intent = self.intent

        goal = self.goal

        footprint = self.footprint

        external = self.external

        principal = self.principal

        state = self.state

        created = self.created

        parent = self.parent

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
            }
        )
        if parent is not UNSET:
            field_dict["parent"] = parent

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        d = dict(src_dict)
        intent = d.pop("intent")

        goal = d.pop("goal")

        footprint = cast(list[str], d.pop("footprint"))

        external = cast(list[str], d.pop("external"))

        principal = d.pop("principal")

        state = d.pop("state")

        created = d.pop("created")

        parent = d.pop("parent", UNSET)

        intent_summary = cls(
            intent=intent,
            goal=goal,
            footprint=footprint,
            external=external,
            principal=principal,
            state=state,
            created=created,
            parent=parent,
        )

        return intent_summary
