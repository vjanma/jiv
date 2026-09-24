# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import Any, Self, TypeVar

from attrs import define as _attrs_define

from ..types import UNSET, Unset

T = TypeVar("T", bound="InitOutPolicy")


@_attrs_define
class InitOutPolicy:
    """The effective policy; {ref, source} or {error} when loading failed.

    Attributes:
        ref (str | Unset): name@version (Article III).
        source (str | Unset): "builtin" or the file path.
        error (str | Unset):
    """

    ref: str | Unset = UNSET
    source: str | Unset = UNSET
    error: str | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        ref = self.ref

        source = self.source

        error = self.error

        field_dict: dict[str, Any] = {}

        field_dict.update({})
        if ref is not UNSET:
            field_dict["ref"] = ref
        if source is not UNSET:
            field_dict["source"] = source
        if error is not UNSET:
            field_dict["error"] = error

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        d = dict(src_dict)
        ref = d.pop("ref", UNSET)

        source = d.pop("source", UNSET)

        error = d.pop("error", UNSET)

        init_out_policy = cls(
            ref=ref,
            source=source,
            error=error,
        )

        return init_out_policy
