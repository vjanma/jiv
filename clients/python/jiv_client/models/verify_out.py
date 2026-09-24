# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, Self, TypeVar

from attrs import define as _attrs_define

if TYPE_CHECKING:
    from ..models.claim_verification import ClaimVerification
    from ..models.policy_ref import PolicyRef


T = TypeVar("T", bound="VerifyOut")


@_attrs_define
class VerifyOut:
    """
    Attributes:
        policy (PolicyRef): How outputs name a policy (Article III: always adjacent to any verdict).
            internal/verbs/common.go PolicyRef; tier is absent from schemas/common-v0.json's policyRef def — a documented
            divergence, see contracts/README.md.
        per_claim (list[ClaimVerification]):
    """

    policy: PolicyRef
    per_claim: list[ClaimVerification]

    def to_dict(self) -> dict[str, Any]:
        policy = self.policy.to_dict()

        per_claim = []
        for per_claim_item_data in self.per_claim:
            per_claim_item = per_claim_item_data.to_dict()
            per_claim.append(per_claim_item)

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "policy": policy,
                "per_claim": per_claim,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        from ..models.claim_verification import ClaimVerification
        from ..models.policy_ref import PolicyRef

        d = dict(src_dict)
        policy = PolicyRef.from_dict(d.pop("policy"))

        per_claim = []
        _per_claim = d.pop("per_claim")
        for per_claim_item_data in _per_claim:
            per_claim_item = ClaimVerification.from_dict(per_claim_item_data)

            per_claim.append(per_claim_item)

        verify_out = cls(
            policy=policy,
            per_claim=per_claim,
        )

        return verify_out
