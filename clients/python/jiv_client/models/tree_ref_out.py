# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, Self, TypeVar

from attrs import define as _attrs_define

from ..types import UNSET, Unset

if TYPE_CHECKING:
    from ..models.digest import Digest


T = TypeVar("T", bound="TreeRefOut")


@_attrs_define
class TreeRefOut:
    """A {tree, commit?} pair in outputs (internal/verbs/adopt.go TreeRefOut).

    Attributes:
        tree (Digest): A {kind, value} digest pair (Article VIII); kinds are closed (D-20 adds the git-commit kinds).
        commit (Digest | Unset): A {kind, value} digest pair (Article VIII); kinds are closed (D-20 adds the git-commit
            kinds).
    """

    tree: Digest
    commit: Digest | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        tree = self.tree.to_dict()

        commit: dict[str, Any] | Unset = UNSET
        if not isinstance(self.commit, Unset):
            commit = self.commit.to_dict()

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "tree": tree,
            }
        )
        if commit is not UNSET:
            field_dict["commit"] = commit

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        from ..models.digest import Digest

        d = dict(src_dict)
        tree = Digest.from_dict(d.pop("tree"))

        _commit = d.pop("commit", UNSET)
        commit: Digest | Unset
        if isinstance(_commit, Unset):
            commit = UNSET
        else:
            commit = Digest.from_dict(_commit)

        tree_ref_out = cls(
            tree=tree,
            commit=commit,
        )

        return tree_ref_out
