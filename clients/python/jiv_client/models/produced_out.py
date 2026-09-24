# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, Self, TypeVar

from attrs import define as _attrs_define

if TYPE_CHECKING:
    from ..models.digest import Digest


T = TypeVar("T", bound="ProducedOut")


@_attrs_define
class ProducedOut:
    """The durable-line commit an admission produced.

    Attributes:
        commit (Digest): A {kind, value} digest pair (Article VIII); kinds are closed (D-20 adds the git-commit kinds).
        ref (str):
        mover (str):
    """

    commit: Digest
    ref: str
    mover: str

    def to_dict(self) -> dict[str, Any]:
        commit = self.commit.to_dict()

        ref = self.ref

        mover = self.mover

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "commit": commit,
                "ref": ref,
                "mover": mover,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        from ..models.digest import Digest

        d = dict(src_dict)
        commit = Digest.from_dict(d.pop("commit"))

        ref = d.pop("ref")

        mover = d.pop("mover")

        produced_out = cls(
            commit=commit,
            ref=ref,
            mover=mover,
        )

        return produced_out
