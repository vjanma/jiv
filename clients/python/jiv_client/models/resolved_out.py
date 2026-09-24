# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import Any, Self, TypeVar

from attrs import define as _attrs_define

from ..types import UNSET, Unset

T = TypeVar("T", bound="ResolvedOut")


@_attrs_define
class ResolvedOut:
    """How the target was resolved (internal/verbs/why.go ResolvedOut).

    Attributes:
        commit (str | Unset):
        trailer (str | Unset):
        claim (str | Unset):
    """

    commit: str | Unset = UNSET
    trailer: str | Unset = UNSET
    claim: str | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        commit = self.commit

        trailer = self.trailer

        claim = self.claim

        field_dict: dict[str, Any] = {}

        field_dict.update({})
        if commit is not UNSET:
            field_dict["commit"] = commit
        if trailer is not UNSET:
            field_dict["trailer"] = trailer
        if claim is not UNSET:
            field_dict["claim"] = claim

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        d = dict(src_dict)
        commit = d.pop("commit", UNSET)

        trailer = d.pop("trailer", UNSET)

        claim = d.pop("claim", UNSET)

        resolved_out = cls(
            commit=commit,
            trailer=trailer,
            claim=claim,
        )

        return resolved_out
