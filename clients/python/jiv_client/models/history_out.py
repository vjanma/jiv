# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import Any, Self, TypeVar, cast

from attrs import define as _attrs_define

T = TypeVar("T", bound="HistoryOut")


@_attrs_define
class HistoryOut:
    """
    Attributes:
        claim (str):
        state (str):
        reason (str):
        paths (list[str]):
        age (str):
    """

    claim: str
    state: str
    reason: str
    paths: list[str]
    age: str

    def to_dict(self) -> dict[str, Any]:
        claim = self.claim

        state = self.state

        reason = self.reason

        paths = self.paths

        age = self.age

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "claim": claim,
                "state": state,
                "reason": reason,
                "paths": paths,
                "age": age,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        d = dict(src_dict)
        claim = d.pop("claim")

        state = d.pop("state")

        reason = d.pop("reason")

        paths = cast(list[str], d.pop("paths"))

        age = d.pop("age")

        history_out = cls(
            claim=claim,
            state=state,
            reason=reason,
            paths=paths,
            age=age,
        )

        return history_out
