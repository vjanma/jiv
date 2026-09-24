# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, Self, TypeVar

from attrs import define as _attrs_define

from ..models.admission_out_decision import AdmissionOutDecision
from ..models.admission_out_mode import AdmissionOutMode
from ..types import UNSET, Unset

if TYPE_CHECKING:
    from ..models.policy_ref import PolicyRef
    from ..models.produced_out import ProducedOut


T = TypeVar("T", bound="AdmissionOut")


@_attrs_define
class AdmissionOut:
    """Admission summary in a why answer (internal/verbs/why.go AdmissionOut).

    Attributes:
        admission (str):
        decision (AdmissionOutDecision):
        policy (PolicyRef): How outputs name a policy (Article III: always adjacent to any verdict).
            internal/verbs/common.go PolicyRef; tier is absent from schemas/common-v0.json's policyRef def — a documented
            divergence, see contracts/README.md.
        text (str):
        mode (AdmissionOutMode):
        created (str):
        produced (ProducedOut | Unset): The durable-line commit an admission produced.
        commit_reachable_from_durable_line (bool | Unset): Absent when reachable; false after a force-push (spec edge
            case).
    """

    admission: str
    decision: AdmissionOutDecision
    policy: PolicyRef
    text: str
    mode: AdmissionOutMode
    created: str
    produced: ProducedOut | Unset = UNSET
    commit_reachable_from_durable_line: bool | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        admission = self.admission

        decision = self.decision.value

        policy = self.policy.to_dict()

        text = self.text

        mode = self.mode.value

        created = self.created

        produced: dict[str, Any] | Unset = UNSET
        if not isinstance(self.produced, Unset):
            produced = self.produced.to_dict()

        commit_reachable_from_durable_line = self.commit_reachable_from_durable_line

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "admission": admission,
                "decision": decision,
                "policy": policy,
                "text": text,
                "mode": mode,
                "created": created,
            }
        )
        if produced is not UNSET:
            field_dict["produced"] = produced
        if commit_reachable_from_durable_line is not UNSET:
            field_dict["commit_reachable_from_durable_line"] = (
                commit_reachable_from_durable_line
            )

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        from ..models.policy_ref import PolicyRef
        from ..models.produced_out import ProducedOut

        d = dict(src_dict)
        admission = d.pop("admission")

        decision = AdmissionOutDecision(d.pop("decision"))

        policy = PolicyRef.from_dict(d.pop("policy"))

        text = d.pop("text")

        mode = AdmissionOutMode(d.pop("mode"))

        created = d.pop("created")

        _produced = d.pop("produced", UNSET)
        produced: ProducedOut | Unset
        if isinstance(_produced, Unset):
            produced = UNSET
        else:
            produced = ProducedOut.from_dict(_produced)

        commit_reachable_from_durable_line = d.pop(
            "commit_reachable_from_durable_line", UNSET
        )

        admission_out = cls(
            admission=admission,
            decision=decision,
            policy=policy,
            text=text,
            mode=mode,
            created=created,
            produced=produced,
            commit_reachable_from_durable_line=commit_reachable_from_durable_line,
        )

        return admission_out
