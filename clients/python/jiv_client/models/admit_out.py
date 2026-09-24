# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, Self, TypeVar, cast

from attrs import define as _attrs_define

from ..models.admit_out_decision import AdmitOutDecision
from ..models.admit_out_mode import AdmitOutMode
from ..models.admit_out_state import AdmitOutState
from ..types import UNSET, Unset

if TYPE_CHECKING:
    from ..models.intent_state import IntentState
    from ..models.policy_ref import PolicyRef
    from ..models.produced_out import ProducedOut
    from ..models.route_out import RouteOut
    from ..models.sibling_out import SiblingOut


T = TypeVar("T", bound="AdmitOut")


@_attrs_define
class AdmitOut:
    """The verdict (contracts/schemas/verdict.schema.json): evaluate()'s decision core plus the recorded admission's
    context.

        Attributes:
            claim (str):
            decision (AdmitOutDecision):
            policy (PolicyRef): How outputs name a policy (Article III: always adjacent to any verdict).
                internal/verbs/common.go PolicyRef; tier is absent from schemas/common-v0.json's policyRef def — a documented
                divergence, see contracts/README.md.
            unmet (list[str]):
            text (str): FR-508 wording; the policy name and version are always adjacent (Article III).
            state (AdmitOutState):
            intent (IntentState):
            siblings (list[SiblingOut]):
            satisfied_by (list[str]):
            mode (AdmitOutMode):
            unmet_empty_because (str | Unset):
            route (RouteOut | Unset):
            admission (str | Unset):
            produced (ProducedOut | Unset): The durable-line commit an admission produced.
    """

    claim: str
    decision: AdmitOutDecision
    policy: PolicyRef
    unmet: list[str]
    text: str
    state: AdmitOutState
    intent: IntentState
    siblings: list[SiblingOut]
    satisfied_by: list[str]
    mode: AdmitOutMode
    unmet_empty_because: str | Unset = UNSET
    route: RouteOut | Unset = UNSET
    admission: str | Unset = UNSET
    produced: ProducedOut | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        claim = self.claim

        decision = self.decision.value

        policy = self.policy.to_dict()

        unmet = self.unmet

        text = self.text

        state = self.state.value

        intent = self.intent.to_dict()

        siblings = []
        for siblings_item_data in self.siblings:
            siblings_item = siblings_item_data.to_dict()
            siblings.append(siblings_item)

        satisfied_by = self.satisfied_by

        mode = self.mode.value

        unmet_empty_because = self.unmet_empty_because

        route: dict[str, Any] | Unset = UNSET
        if not isinstance(self.route, Unset):
            route = self.route.to_dict()

        admission = self.admission

        produced: dict[str, Any] | Unset = UNSET
        if not isinstance(self.produced, Unset):
            produced = self.produced.to_dict()

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "claim": claim,
                "decision": decision,
                "policy": policy,
                "unmet": unmet,
                "text": text,
                "state": state,
                "intent": intent,
                "siblings": siblings,
                "satisfied_by": satisfied_by,
                "mode": mode,
            }
        )
        if unmet_empty_because is not UNSET:
            field_dict["unmet_empty_because"] = unmet_empty_because
        if route is not UNSET:
            field_dict["route"] = route
        if admission is not UNSET:
            field_dict["admission"] = admission
        if produced is not UNSET:
            field_dict["produced"] = produced

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        from ..models.intent_state import IntentState
        from ..models.policy_ref import PolicyRef
        from ..models.produced_out import ProducedOut
        from ..models.route_out import RouteOut
        from ..models.sibling_out import SiblingOut

        d = dict(src_dict)
        claim = d.pop("claim")

        decision = AdmitOutDecision(d.pop("decision"))

        policy = PolicyRef.from_dict(d.pop("policy"))

        unmet = cast(list[str], d.pop("unmet"))

        text = d.pop("text")

        state = AdmitOutState(d.pop("state"))

        intent = IntentState.from_dict(d.pop("intent"))

        siblings = []
        _siblings = d.pop("siblings")
        for siblings_item_data in _siblings:
            siblings_item = SiblingOut.from_dict(siblings_item_data)

            siblings.append(siblings_item)

        satisfied_by = cast(list[str], d.pop("satisfied_by"))

        mode = AdmitOutMode(d.pop("mode"))

        unmet_empty_because = d.pop("unmet_empty_because", UNSET)

        _route = d.pop("route", UNSET)
        route: RouteOut | Unset
        if isinstance(_route, Unset):
            route = UNSET
        else:
            route = RouteOut.from_dict(_route)

        admission = d.pop("admission", UNSET)

        _produced = d.pop("produced", UNSET)
        produced: ProducedOut | Unset
        if isinstance(_produced, Unset):
            produced = UNSET
        else:
            produced = ProducedOut.from_dict(_produced)

        admit_out = cls(
            claim=claim,
            decision=decision,
            policy=policy,
            unmet=unmet,
            text=text,
            state=state,
            intent=intent,
            siblings=siblings,
            satisfied_by=satisfied_by,
            mode=mode,
            unmet_empty_because=unmet_empty_because,
            route=route,
            admission=admission,
            produced=produced,
        )

        return admit_out
