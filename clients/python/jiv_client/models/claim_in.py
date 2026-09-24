# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import Any, Self, TypeVar

from attrs import define as _attrs_define

from ..types import UNSET, Unset

T = TypeVar("T", bound="ClaimIn")


@_attrs_define
class ClaimIn:
    """Flags of `jiv claim` (cmd/jiv/main.go verbFlags).

    Attributes:
        attempt (str | Unset):
        rationale (str | Unset): Producer-supplied rationale text; recorded as a C-4 assertion tagged producer-supplied.
        rationale_file (str | Unset):
        fulfills (bool | Unset):
        stamp (bool | Unset):
    """

    attempt: str | Unset = UNSET
    rationale: str | Unset = UNSET
    rationale_file: str | Unset = UNSET
    fulfills: bool | Unset = UNSET
    stamp: bool | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        attempt = self.attempt

        rationale = self.rationale

        rationale_file = self.rationale_file

        fulfills = self.fulfills

        stamp = self.stamp

        field_dict: dict[str, Any] = {}

        field_dict.update({})
        if attempt is not UNSET:
            field_dict["attempt"] = attempt
        if rationale is not UNSET:
            field_dict["rationale"] = rationale
        if rationale_file is not UNSET:
            field_dict["rationale_file"] = rationale_file
        if fulfills is not UNSET:
            field_dict["fulfills"] = fulfills
        if stamp is not UNSET:
            field_dict["stamp"] = stamp

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        d = dict(src_dict)
        attempt = d.pop("attempt", UNSET)

        rationale = d.pop("rationale", UNSET)

        rationale_file = d.pop("rationale_file", UNSET)

        fulfills = d.pop("fulfills", UNSET)

        stamp = d.pop("stamp", UNSET)

        claim_in = cls(
            attempt=attempt,
            rationale=rationale,
            rationale_file=rationale_file,
            fulfills=fulfills,
            stamp=stamp,
        )

        return claim_in
