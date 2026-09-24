# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, Self, TypeVar, cast

from attrs import define as _attrs_define

from ..models.claim_out_coverage import ClaimOutCoverage
from ..types import UNSET, Unset

if TYPE_CHECKING:
    from ..models.digest import Digest
    from ..models.tree_ref_out import TreeRefOut


T = TypeVar("T", bound="ClaimOut")


@_attrs_define
class ClaimOut:
    """
    Attributes:
        claim (str):
        intent (str):
        attempt (str):
        producer (str):
        base (TreeRefOut): A {tree, commit?} pair in outputs (internal/verbs/adopt.go TreeRefOut).
        candidate (TreeRefOut): A {tree, commit?} pair in outputs (internal/verbs/adopt.go TreeRefOut).
        changed_paths (list[str]):
        lines_changed (int):
        coverage (ClaimOutCoverage):
        authorship (str): Per-hunk authorship summary; unknown covers coverage gaps.
        siblings (list[str]):
        tree_ref (str): The refs/jiv/claims/<id> ref holding the candidate tree until its TTL.
        expires (str):
        rationale (list[str]):
        state (str):
        fulfills (bool):
        created (str):
        swept_expired_refs (list[str]): Claim tree refs the sweeper removed before this claim (D-28).
        siblings_empty_because (str | Unset):
        supersedes (str | Unset):
        rationale_empty_because (str | Unset):
        commit (Digest | Unset): A {kind, value} digest pair (Article VIII); kinds are closed (D-20 adds the git-commit
            kinds).
        trailer (str | Unset): The Jiv-Claim trailer text (Article I: the only git-history write).
    """

    claim: str
    intent: str
    attempt: str
    producer: str
    base: TreeRefOut
    candidate: TreeRefOut
    changed_paths: list[str]
    lines_changed: int
    coverage: ClaimOutCoverage
    authorship: str
    siblings: list[str]
    tree_ref: str
    expires: str
    rationale: list[str]
    state: str
    fulfills: bool
    created: str
    swept_expired_refs: list[str]
    siblings_empty_because: str | Unset = UNSET
    supersedes: str | Unset = UNSET
    rationale_empty_because: str | Unset = UNSET
    commit: Digest | Unset = UNSET
    trailer: str | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        claim = self.claim

        intent = self.intent

        attempt = self.attempt

        producer = self.producer

        base = self.base.to_dict()

        candidate = self.candidate.to_dict()

        changed_paths = self.changed_paths

        lines_changed = self.lines_changed

        coverage = self.coverage.value

        authorship = self.authorship

        siblings = self.siblings

        tree_ref = self.tree_ref

        expires = self.expires

        rationale = self.rationale

        state = self.state

        fulfills = self.fulfills

        created = self.created

        swept_expired_refs = self.swept_expired_refs

        siblings_empty_because = self.siblings_empty_because

        supersedes = self.supersedes

        rationale_empty_because = self.rationale_empty_because

        commit: dict[str, Any] | Unset = UNSET
        if not isinstance(self.commit, Unset):
            commit = self.commit.to_dict()

        trailer = self.trailer

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "claim": claim,
                "intent": intent,
                "attempt": attempt,
                "producer": producer,
                "base": base,
                "candidate": candidate,
                "changed_paths": changed_paths,
                "lines_changed": lines_changed,
                "coverage": coverage,
                "authorship": authorship,
                "siblings": siblings,
                "tree_ref": tree_ref,
                "expires": expires,
                "rationale": rationale,
                "state": state,
                "fulfills": fulfills,
                "created": created,
                "swept_expired_refs": swept_expired_refs,
            }
        )
        if siblings_empty_because is not UNSET:
            field_dict["siblings_empty_because"] = siblings_empty_because
        if supersedes is not UNSET:
            field_dict["supersedes"] = supersedes
        if rationale_empty_because is not UNSET:
            field_dict["rationale_empty_because"] = rationale_empty_because
        if commit is not UNSET:
            field_dict["commit"] = commit
        if trailer is not UNSET:
            field_dict["trailer"] = trailer

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        from ..models.digest import Digest
        from ..models.tree_ref_out import TreeRefOut

        d = dict(src_dict)
        claim = d.pop("claim")

        intent = d.pop("intent")

        attempt = d.pop("attempt")

        producer = d.pop("producer")

        base = TreeRefOut.from_dict(d.pop("base"))

        candidate = TreeRefOut.from_dict(d.pop("candidate"))

        changed_paths = cast(list[str], d.pop("changed_paths"))

        lines_changed = d.pop("lines_changed")

        coverage = ClaimOutCoverage(d.pop("coverage"))

        authorship = d.pop("authorship")

        siblings = cast(list[str], d.pop("siblings"))

        tree_ref = d.pop("tree_ref")

        expires = d.pop("expires")

        rationale = cast(list[str], d.pop("rationale"))

        state = d.pop("state")

        fulfills = d.pop("fulfills")

        created = d.pop("created")

        swept_expired_refs = cast(list[str], d.pop("swept_expired_refs"))

        siblings_empty_because = d.pop("siblings_empty_because", UNSET)

        supersedes = d.pop("supersedes", UNSET)

        rationale_empty_because = d.pop("rationale_empty_because", UNSET)

        _commit = d.pop("commit", UNSET)
        commit: Digest | Unset
        if isinstance(_commit, Unset):
            commit = UNSET
        else:
            commit = Digest.from_dict(_commit)

        trailer = d.pop("trailer", UNSET)

        claim_out = cls(
            claim=claim,
            intent=intent,
            attempt=attempt,
            producer=producer,
            base=base,
            candidate=candidate,
            changed_paths=changed_paths,
            lines_changed=lines_changed,
            coverage=coverage,
            authorship=authorship,
            siblings=siblings,
            tree_ref=tree_ref,
            expires=expires,
            rationale=rationale,
            state=state,
            fulfills=fulfills,
            created=created,
            swept_expired_refs=swept_expired_refs,
            siblings_empty_because=siblings_empty_because,
            supersedes=supersedes,
            rationale_empty_because=rationale_empty_because,
            commit=commit,
            trailer=trailer,
        )

        return claim_out
