# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, Self, TypeVar, cast

from attrs import define as _attrs_define

if TYPE_CHECKING:
    from ..models.policy_ref import PolicyRef


T = TypeVar("T", bound="ReceiptOut")


@_attrs_define
class ReceiptOut:
    """A receipt summary; status carries the FR-408 expiry overlay (`pass; evidence expired`, D-23).

    Attributes:
        receipt (str):
        check (str):
        check_version (str):
        verifier (str):
        final_state (str):
        status (str):
        policy (PolicyRef): How outputs name a policy (Article III: always adjacent to any verdict).
            internal/verbs/common.go PolicyRef; tier is absent from schemas/common-v0.json's policyRef def — a documented
            divergence, see contracts/README.md.
        memo_key (str):
        executions (int):
        reused (bool):
        evidence (list[str]):
        issued (str):
        expires (str):
    """

    receipt: str
    check: str
    check_version: str
    verifier: str
    final_state: str
    status: str
    policy: PolicyRef
    memo_key: str
    executions: int
    reused: bool
    evidence: list[str]
    issued: str
    expires: str

    def to_dict(self) -> dict[str, Any]:
        receipt = self.receipt

        check = self.check

        check_version = self.check_version

        verifier = self.verifier

        final_state = self.final_state

        status = self.status

        policy = self.policy.to_dict()

        memo_key = self.memo_key

        executions = self.executions

        reused = self.reused

        evidence = self.evidence

        issued = self.issued

        expires = self.expires

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "receipt": receipt,
                "check": check,
                "check_version": check_version,
                "verifier": verifier,
                "final_state": final_state,
                "status": status,
                "policy": policy,
                "memo_key": memo_key,
                "executions": executions,
                "reused": reused,
                "evidence": evidence,
                "issued": issued,
                "expires": expires,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        from ..models.policy_ref import PolicyRef

        d = dict(src_dict)
        receipt = d.pop("receipt")

        check = d.pop("check")

        check_version = d.pop("check_version")

        verifier = d.pop("verifier")

        final_state = d.pop("final_state")

        status = d.pop("status")

        policy = PolicyRef.from_dict(d.pop("policy"))

        memo_key = d.pop("memo_key")

        executions = d.pop("executions")

        reused = d.pop("reused")

        evidence = cast(list[str], d.pop("evidence"))

        issued = d.pop("issued")

        expires = d.pop("expires")

        receipt_out = cls(
            receipt=receipt,
            check=check,
            check_version=check_version,
            verifier=verifier,
            final_state=final_state,
            status=status,
            policy=policy,
            memo_key=memo_key,
            executions=executions,
            reused=reused,
            evidence=evidence,
            issued=issued,
            expires=expires,
        )

        return receipt_out
