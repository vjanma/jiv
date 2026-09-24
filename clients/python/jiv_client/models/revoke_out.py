# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, Self, TypeVar

from attrs import define as _attrs_define

from ..models.revoke_out_decision import RevokeOutDecision

if TYPE_CHECKING:
    from ..models.revoke_out_scope import RevokeOutScope


T = TypeVar("T", bound="RevokeOut")


@_attrs_define
class RevokeOut:
    """Declared output shape of revoke (FR-601..603, T-52). Not produced in this build.

    Attributes:
        revert_claim (str):
        decision (RevokeOutDecision):
        scope (RevokeOutScope): Honest scope report: covered, excluded, unknown_external_effects.
    """

    revert_claim: str
    decision: RevokeOutDecision
    scope: RevokeOutScope

    def to_dict(self) -> dict[str, Any]:
        revert_claim = self.revert_claim

        decision = self.decision.value

        scope = self.scope.to_dict()

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "revert_claim": revert_claim,
                "decision": decision,
                "scope": scope,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        from ..models.revoke_out_scope import RevokeOutScope

        d = dict(src_dict)
        revert_claim = d.pop("revert_claim")

        decision = RevokeOutDecision(d.pop("decision"))

        scope = RevokeOutScope.from_dict(d.pop("scope"))

        revoke_out = cls(
            revert_claim=revert_claim,
            decision=decision,
            scope=scope,
        )

        return revoke_out
