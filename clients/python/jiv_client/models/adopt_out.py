# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, Self, TypeVar

from attrs import define as _attrs_define

from ..models.adopt_out_coverage import AdoptOutCoverage
from ..types import UNSET, Unset

if TYPE_CHECKING:
    from ..models.adopt_out_host import AdoptOutHost
    from ..models.tree_ref_out import TreeRefOut


T = TypeVar("T", bound="AdoptOut")


@_attrs_define
class AdoptOut:
    """
    Attributes:
        attempt (str):
        intent (str):
        producer (str):
        host (AdoptOutHost):
        base (TreeRefOut): A {tree, commit?} pair in outputs (internal/verbs/adopt.go TreeRefOut).
        coverage (AdoptOutCoverage):
        state (str):
        created (str):
        parent (str | Unset): Parent attempt id: a second producer writes a child attempt with an immutable base
            (FR-206).
    """

    attempt: str
    intent: str
    producer: str
    host: AdoptOutHost
    base: TreeRefOut
    coverage: AdoptOutCoverage
    state: str
    created: str
    parent: str | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        attempt = self.attempt

        intent = self.intent

        producer = self.producer

        host = self.host.to_dict()

        base = self.base.to_dict()

        coverage = self.coverage.value

        state = self.state

        created = self.created

        parent = self.parent

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "attempt": attempt,
                "intent": intent,
                "producer": producer,
                "host": host,
                "base": base,
                "coverage": coverage,
                "state": state,
                "created": created,
            }
        )
        if parent is not UNSET:
            field_dict["parent"] = parent

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        from ..models.adopt_out_host import AdoptOutHost
        from ..models.tree_ref_out import TreeRefOut

        d = dict(src_dict)
        attempt = d.pop("attempt")

        intent = d.pop("intent")

        producer = d.pop("producer")

        host = AdoptOutHost.from_dict(d.pop("host"))

        base = TreeRefOut.from_dict(d.pop("base"))

        coverage = AdoptOutCoverage(d.pop("coverage"))

        state = d.pop("state")

        created = d.pop("created")

        parent = d.pop("parent", UNSET)

        adopt_out = cls(
            attempt=attempt,
            intent=intent,
            producer=producer,
            host=host,
            base=base,
            coverage=coverage,
            state=state,
            created=created,
            parent=parent,
        )

        return adopt_out
