# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import Any, Self, TypeVar

from attrs import define as _attrs_define

from ..models.admit_in_mode import AdmitInMode
from ..types import UNSET, Unset

T = TypeVar("T", bound="AdmitIn")


@_attrs_define
class AdmitIn:
    """Flags of `jiv admit` (cmd/jiv/main.go verbFlags).

    Attributes:
        claim (str | Unset):
        mode (AdmitInMode | Unset): D-07 enum; only local is accepted in this build.
        commit (str | Unset): The stamped commit to admit; defaults to the attempt worktree's HEAD.
    """

    claim: str | Unset = UNSET
    mode: AdmitInMode | Unset = UNSET
    commit: str | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        claim = self.claim

        mode: str | Unset = UNSET
        if not isinstance(self.mode, Unset):
            mode = self.mode.value

        commit = self.commit

        field_dict: dict[str, Any] = {}

        field_dict.update({})
        if claim is not UNSET:
            field_dict["claim"] = claim
        if mode is not UNSET:
            field_dict["mode"] = mode
        if commit is not UNSET:
            field_dict["commit"] = commit

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        d = dict(src_dict)
        claim = d.pop("claim", UNSET)

        _mode = d.pop("mode", UNSET)
        mode: AdmitInMode | Unset
        if isinstance(_mode, Unset):
            mode = UNSET
        else:
            mode = AdmitInMode(_mode)

        commit = d.pop("commit", UNSET)

        admit_in = cls(
            claim=claim,
            mode=mode,
            commit=commit,
        )

        return admit_in
