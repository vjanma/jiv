# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import Any, Self, TypeVar

from attrs import define as _attrs_define

T = TypeVar("T", bound="GapOut")


@_attrs_define
class GapOut:
    """A required check with no usable receipt, and why.

    Attributes:
        check (str):
        reason (str):
    """

    check: str
    reason: str

    def to_dict(self) -> dict[str, Any]:
        check = self.check

        reason = self.reason

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "check": check,
                "reason": reason,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        d = dict(src_dict)
        check = d.pop("check")

        reason = d.pop("reason")

        gap_out = cls(
            check=check,
            reason=reason,
        )

        return gap_out
