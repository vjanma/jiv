# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import Any, Self, TypeVar

from attrs import define as _attrs_define

from ..models.digest_kind import DigestKind

T = TypeVar("T", bound="Digest")


@_attrs_define
class Digest:
    """A {kind, value} digest pair (Article VIII); kinds are closed (D-20 adds the git-commit kinds).

    Attributes:
        kind (DigestKind):
        value (str):
    """

    kind: DigestKind
    value: str

    def to_dict(self) -> dict[str, Any]:
        kind = self.kind.value

        value = self.value

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "kind": kind,
                "value": value,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        d = dict(src_dict)
        kind = DigestKind(d.pop("kind"))

        value = d.pop("value")

        digest = cls(
            kind=kind,
            value=value,
        )

        return digest
