# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, Self, TypeVar, cast

from attrs import define as _attrs_define

from ..models.claim_summary_coverage import ClaimSummaryCoverage
from ..types import UNSET, Unset

if TYPE_CHECKING:
    from ..models.tree_ref_out import TreeRefOut


T = TypeVar("T", bound="ClaimSummary")


@_attrs_define
class ClaimSummary:
    """Claim summary in a why answer (internal/verbs/why.go ClaimSummary).

    Attributes:
        claim (str):
        state (str):
        producer (str):
        principal (str):
        host (str):
        base (TreeRefOut): A {tree, commit?} pair in outputs (internal/verbs/adopt.go TreeRefOut).
        candidate (TreeRefOut): A {tree, commit?} pair in outputs (internal/verbs/adopt.go TreeRefOut).
        changed_paths (list[str]):
        coverage (ClaimSummaryCoverage):
        rationale (list[str]):
        fulfills (bool):
        created (str):
        supersedes (str | Unset):
    """

    claim: str
    state: str
    producer: str
    principal: str
    host: str
    base: TreeRefOut
    candidate: TreeRefOut
    changed_paths: list[str]
    coverage: ClaimSummaryCoverage
    rationale: list[str]
    fulfills: bool
    created: str
    supersedes: str | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        claim = self.claim

        state = self.state

        producer = self.producer

        principal = self.principal

        host = self.host

        base = self.base.to_dict()

        candidate = self.candidate.to_dict()

        changed_paths = self.changed_paths

        coverage = self.coverage.value

        rationale = self.rationale

        fulfills = self.fulfills

        created = self.created

        supersedes = self.supersedes

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "claim": claim,
                "state": state,
                "producer": producer,
                "principal": principal,
                "host": host,
                "base": base,
                "candidate": candidate,
                "changed_paths": changed_paths,
                "coverage": coverage,
                "rationale": rationale,
                "fulfills": fulfills,
                "created": created,
            }
        )
        if supersedes is not UNSET:
            field_dict["supersedes"] = supersedes

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        from ..models.tree_ref_out import TreeRefOut

        d = dict(src_dict)
        claim = d.pop("claim")

        state = d.pop("state")

        producer = d.pop("producer")

        principal = d.pop("principal")

        host = d.pop("host")

        base = TreeRefOut.from_dict(d.pop("base"))

        candidate = TreeRefOut.from_dict(d.pop("candidate"))

        changed_paths = cast(list[str], d.pop("changed_paths"))

        coverage = ClaimSummaryCoverage(d.pop("coverage"))

        rationale = cast(list[str], d.pop("rationale"))

        fulfills = d.pop("fulfills")

        created = d.pop("created")

        supersedes = d.pop("supersedes", UNSET)

        claim_summary = cls(
            claim=claim,
            state=state,
            producer=producer,
            principal=principal,
            host=host,
            base=base,
            candidate=candidate,
            changed_paths=changed_paths,
            coverage=coverage,
            rationale=rationale,
            fulfills=fulfills,
            created=created,
            supersedes=supersedes,
        )

        return claim_summary
