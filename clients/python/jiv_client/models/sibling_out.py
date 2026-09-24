# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import Any, Self, TypeVar

from attrs import define as _attrs_define

T = TypeVar("T", bound="SiblingOut")


@_attrs_define
class SiblingOut:
    """
    Attributes:
        claim (str):
        state (str):
    """

    claim: str
    state: str

    def to_dict(self) -> dict[str, Any]:
        claim = self.claim

        state = self.state

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "claim": claim,
                "state": state,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        d = dict(src_dict)
        claim = d.pop("claim")

        state = d.pop("state")

        sibling_out = cls(
            claim=claim,
            state=state,
        )

        return sibling_out
