# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import Any, Self, TypeVar

from attrs import define as _attrs_define

from ..types import UNSET, Unset

T = TypeVar("T", bound="SignerRevokedOut")


@_attrs_define
class SignerRevokedOut:
    """Token-revocation display in a why answer (internal/verbs/why.go SignerRevokedOut, WS3.3/EC-8) — the signing pair is
    revoked; the recorded signature and any admission are never rewritten (Article V).

        Attributes:
            principal (str):
            agent_id (str):
            revoked_at (str): The governing (earliest) revocation time for the pair, RFC 3339 UTC (contract §5).
            record (str): The token-revoke audit record carrying the revocation.
            note (str): Words the display by when the revocation happened relative to the records (contract §5, including
                the stale-view anomaly).
            reason (str | Unset):
    """

    principal: str
    agent_id: str
    revoked_at: str
    record: str
    note: str
    reason: str | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        principal = self.principal

        agent_id = self.agent_id

        revoked_at = self.revoked_at

        record = self.record

        note = self.note

        reason = self.reason

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "principal": principal,
                "agent_id": agent_id,
                "revoked_at": revoked_at,
                "record": record,
                "note": note,
            }
        )
        if reason is not UNSET:
            field_dict["reason"] = reason

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        d = dict(src_dict)
        principal = d.pop("principal")

        agent_id = d.pop("agent_id")

        revoked_at = d.pop("revoked_at")

        record = d.pop("record")

        note = d.pop("note")

        reason = d.pop("reason", UNSET)

        signer_revoked_out = cls(
            principal=principal,
            agent_id=agent_id,
            revoked_at=revoked_at,
            record=record,
            note=note,
            reason=reason,
        )

        return signer_revoked_out
