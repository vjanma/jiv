# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, Self, TypeVar, cast

from attrs import define as _attrs_define

from ..types import UNSET, Unset

if TYPE_CHECKING:
    from ..models.admission_out import AdmissionOut
    from ..models.claim_summary import ClaimSummary
    from ..models.intent_summary import IntentSummary
    from ..models.receipt_out import ReceiptOut
    from ..models.resolved_out import ResolvedOut
    from ..models.revocation_out import RevocationOut
    from ..models.sibling_out import SiblingOut
    from ..models.signer_revoked_out import SignerRevokedOut


T = TypeVar("T", bound="WhyOut")


@_attrs_define
class WhyOut:
    """The provenance chain, or {record: "none"} with the reason (FR-701..703).

    Attributes:
        record (str): "none" when nothing is recorded for the target; otherwise the record kind.
        target (str):
        audit (str): The AuditEntry node appended by this query.
        why (str | Unset): Why no record exists; required when record is "none" (FR-702).
        resolved (ResolvedOut | Unset): How the target was resolved (internal/verbs/why.go ResolvedOut).
        admission (AdmissionOut | Unset): Admission summary in a why answer (internal/verbs/why.go AdmissionOut).
        claim (ClaimSummary | Unset): Claim summary in a why answer (internal/verbs/why.go ClaimSummary).
        intent (IntentSummary | Unset): Intent summary in a why answer (internal/verbs/why.go IntentSummary).
        receipts (list[ReceiptOut] | Unset):
        receipts_empty_because (str | Unset):
        siblings (list[SiblingOut] | Unset):
        siblings_empty_because (str | Unset):
        revocation (RevocationOut | Unset): Revocation summary in a why answer (internal/verbs/why.go RevocationOut).
        signer_revoked (SignerRevokedOut | Unset): Token-revocation display in a why answer (internal/verbs/why.go
            SignerRevokedOut, WS3.3/EC-8) — the signing pair is revoked; the recorded signature and any admission are never
            rewritten (Article V).
        warnings (list[str] | Unset):
        chain (list[str] | Unset):
    """

    record: str
    target: str
    audit: str
    why: str | Unset = UNSET
    resolved: ResolvedOut | Unset = UNSET
    admission: AdmissionOut | Unset = UNSET
    claim: ClaimSummary | Unset = UNSET
    intent: IntentSummary | Unset = UNSET
    receipts: list[ReceiptOut] | Unset = UNSET
    receipts_empty_because: str | Unset = UNSET
    siblings: list[SiblingOut] | Unset = UNSET
    siblings_empty_because: str | Unset = UNSET
    revocation: RevocationOut | Unset = UNSET
    signer_revoked: SignerRevokedOut | Unset = UNSET
    warnings: list[str] | Unset = UNSET
    chain: list[str] | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        record = self.record

        target = self.target

        audit = self.audit

        why = self.why

        resolved: dict[str, Any] | Unset = UNSET
        if not isinstance(self.resolved, Unset):
            resolved = self.resolved.to_dict()

        admission: dict[str, Any] | Unset = UNSET
        if not isinstance(self.admission, Unset):
            admission = self.admission.to_dict()

        claim: dict[str, Any] | Unset = UNSET
        if not isinstance(self.claim, Unset):
            claim = self.claim.to_dict()

        intent: dict[str, Any] | Unset = UNSET
        if not isinstance(self.intent, Unset):
            intent = self.intent.to_dict()

        receipts: list[dict[str, Any]] | Unset = UNSET
        if not isinstance(self.receipts, Unset):
            receipts = []
            for receipts_item_data in self.receipts:
                receipts_item = receipts_item_data.to_dict()
                receipts.append(receipts_item)

        receipts_empty_because = self.receipts_empty_because

        siblings: list[dict[str, Any]] | Unset = UNSET
        if not isinstance(self.siblings, Unset):
            siblings = []
            for siblings_item_data in self.siblings:
                siblings_item = siblings_item_data.to_dict()
                siblings.append(siblings_item)

        siblings_empty_because = self.siblings_empty_because

        revocation: dict[str, Any] | Unset = UNSET
        if not isinstance(self.revocation, Unset):
            revocation = self.revocation.to_dict()

        signer_revoked: dict[str, Any] | Unset = UNSET
        if not isinstance(self.signer_revoked, Unset):
            signer_revoked = self.signer_revoked.to_dict()

        warnings: list[str] | Unset = UNSET
        if not isinstance(self.warnings, Unset):
            warnings = self.warnings

        chain: list[str] | Unset = UNSET
        if not isinstance(self.chain, Unset):
            chain = self.chain

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "record": record,
                "target": target,
                "audit": audit,
            }
        )
        if why is not UNSET:
            field_dict["why"] = why
        if resolved is not UNSET:
            field_dict["resolved"] = resolved
        if admission is not UNSET:
            field_dict["admission"] = admission
        if claim is not UNSET:
            field_dict["claim"] = claim
        if intent is not UNSET:
            field_dict["intent"] = intent
        if receipts is not UNSET:
            field_dict["receipts"] = receipts
        if receipts_empty_because is not UNSET:
            field_dict["receipts_empty_because"] = receipts_empty_because
        if siblings is not UNSET:
            field_dict["siblings"] = siblings
        if siblings_empty_because is not UNSET:
            field_dict["siblings_empty_because"] = siblings_empty_because
        if revocation is not UNSET:
            field_dict["revocation"] = revocation
        if signer_revoked is not UNSET:
            field_dict["signer_revoked"] = signer_revoked
        if warnings is not UNSET:
            field_dict["warnings"] = warnings
        if chain is not UNSET:
            field_dict["chain"] = chain

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        from ..models.admission_out import AdmissionOut
        from ..models.claim_summary import ClaimSummary
        from ..models.intent_summary import IntentSummary
        from ..models.receipt_out import ReceiptOut
        from ..models.resolved_out import ResolvedOut
        from ..models.revocation_out import RevocationOut
        from ..models.sibling_out import SiblingOut
        from ..models.signer_revoked_out import SignerRevokedOut

        d = dict(src_dict)
        record = d.pop("record")

        target = d.pop("target")

        audit = d.pop("audit")

        why = d.pop("why", UNSET)

        _resolved = d.pop("resolved", UNSET)
        resolved: ResolvedOut | Unset
        if isinstance(_resolved, Unset):
            resolved = UNSET
        else:
            resolved = ResolvedOut.from_dict(_resolved)

        _admission = d.pop("admission", UNSET)
        admission: AdmissionOut | Unset
        if isinstance(_admission, Unset):
            admission = UNSET
        else:
            admission = AdmissionOut.from_dict(_admission)

        _claim = d.pop("claim", UNSET)
        claim: ClaimSummary | Unset
        if isinstance(_claim, Unset):
            claim = UNSET
        else:
            claim = ClaimSummary.from_dict(_claim)

        _intent = d.pop("intent", UNSET)
        intent: IntentSummary | Unset
        if isinstance(_intent, Unset):
            intent = UNSET
        else:
            intent = IntentSummary.from_dict(_intent)

        _receipts = d.pop("receipts", UNSET)
        receipts: list[ReceiptOut] | Unset = UNSET
        if _receipts is not UNSET:
            receipts = []
            for receipts_item_data in _receipts:
                receipts_item = ReceiptOut.from_dict(receipts_item_data)

                receipts.append(receipts_item)

        receipts_empty_because = d.pop("receipts_empty_because", UNSET)

        _siblings = d.pop("siblings", UNSET)
        siblings: list[SiblingOut] | Unset = UNSET
        if _siblings is not UNSET:
            siblings = []
            for siblings_item_data in _siblings:
                siblings_item = SiblingOut.from_dict(siblings_item_data)

                siblings.append(siblings_item)

        siblings_empty_because = d.pop("siblings_empty_because", UNSET)

        _revocation = d.pop("revocation", UNSET)
        revocation: RevocationOut | Unset
        if isinstance(_revocation, Unset):
            revocation = UNSET
        else:
            revocation = RevocationOut.from_dict(_revocation)

        _signer_revoked = d.pop("signer_revoked", UNSET)
        signer_revoked: SignerRevokedOut | Unset
        if isinstance(_signer_revoked, Unset):
            signer_revoked = UNSET
        else:
            signer_revoked = SignerRevokedOut.from_dict(_signer_revoked)

        warnings = cast(list[str], d.pop("warnings", UNSET))

        chain = cast(list[str], d.pop("chain", UNSET))

        why_out = cls(
            record=record,
            target=target,
            audit=audit,
            why=why,
            resolved=resolved,
            admission=admission,
            claim=claim,
            intent=intent,
            receipts=receipts,
            receipts_empty_because=receipts_empty_because,
            siblings=siblings,
            siblings_empty_because=siblings_empty_because,
            revocation=revocation,
            signer_revoked=signer_revoked,
            warnings=warnings,
            chain=chain,
        )

        return why_out
