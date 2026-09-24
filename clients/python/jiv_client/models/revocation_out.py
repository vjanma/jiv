# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, Self, TypeVar

from attrs import define as _attrs_define

if TYPE_CHECKING:
    from ..models.revocation_out_scope import RevocationOutScope


T = TypeVar("T", bound="RevocationOut")


@_attrs_define
class RevocationOut:
    """Revocation summary in a why answer (internal/verbs/why.go RevocationOut).

    Attributes:
        revocation (str):
        reason (str):
        via (str):
        scope (RevocationOutScope):
        created (str):
    """

    revocation: str
    reason: str
    via: str
    scope: RevocationOutScope
    created: str

    def to_dict(self) -> dict[str, Any]:
        revocation = self.revocation

        reason = self.reason

        via = self.via

        scope = self.scope.to_dict()

        created = self.created

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "revocation": revocation,
                "reason": reason,
                "via": via,
                "scope": scope,
                "created": created,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        from ..models.revocation_out_scope import RevocationOutScope

        d = dict(src_dict)
        revocation = d.pop("revocation")

        reason = d.pop("reason")

        via = d.pop("via")

        scope = RevocationOutScope.from_dict(d.pop("scope"))

        created = d.pop("created")

        revocation_out = cls(
            revocation=revocation,
            reason=reason,
            via=via,
            scope=scope,
            created=created,
        )

        return revocation_out
