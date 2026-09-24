# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import Any, Self, TypeVar

from attrs import define as _attrs_define

T = TypeVar("T", bound="IntentState")


@_attrs_define
class IntentState:
    """
    Attributes:
        intent (str):
        state (str):
    """

    intent: str
    state: str

    def to_dict(self) -> dict[str, Any]:
        intent = self.intent

        state = self.state

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "intent": intent,
                "state": state,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        d = dict(src_dict)
        intent = d.pop("intent")

        state = d.pop("state")

        intent_state = cls(
            intent=intent,
            state=state,
        )

        return intent_state
