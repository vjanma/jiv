# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, Self, TypeVar

from attrs import define as _attrs_define

from ..types import UNSET, Unset

if TYPE_CHECKING:
    from ..models.model_asserted import ModelAsserted


T = TypeVar("T", bound="AdoptIn")


@_attrs_define
class AdoptIn:
    """Flags of `jiv adopt` (cmd/jiv/main.go verbFlags).

    Attributes:
        host (str | Unset):
        locator (str | Unset):
        intent (str | Unset):
        producer (str | Unset):
        model (ModelAsserted | Unset): The producer's asserted model family, id and version (assertion, not
            attestation).
        parent (str | Unset):
        from_claim (str | Unset):
    """

    host: str | Unset = UNSET
    locator: str | Unset = UNSET
    intent: str | Unset = UNSET
    producer: str | Unset = UNSET
    model: ModelAsserted | Unset = UNSET
    parent: str | Unset = UNSET
    from_claim: str | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        host = self.host

        locator = self.locator

        intent = self.intent

        producer = self.producer

        model: dict[str, Any] | Unset = UNSET
        if not isinstance(self.model, Unset):
            model = self.model.to_dict()

        parent = self.parent

        from_claim = self.from_claim

        field_dict: dict[str, Any] = {}

        field_dict.update({})
        if host is not UNSET:
            field_dict["host"] = host
        if locator is not UNSET:
            field_dict["locator"] = locator
        if intent is not UNSET:
            field_dict["intent"] = intent
        if producer is not UNSET:
            field_dict["producer"] = producer
        if model is not UNSET:
            field_dict["model"] = model
        if parent is not UNSET:
            field_dict["parent"] = parent
        if from_claim is not UNSET:
            field_dict["from_claim"] = from_claim

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        from ..models.model_asserted import ModelAsserted

        d = dict(src_dict)
        host = d.pop("host", UNSET)

        locator = d.pop("locator", UNSET)

        intent = d.pop("intent", UNSET)

        producer = d.pop("producer", UNSET)

        _model = d.pop("model", UNSET)
        model: ModelAsserted | Unset
        if isinstance(_model, Unset):
            model = UNSET
        else:
            model = ModelAsserted.from_dict(_model)

        parent = d.pop("parent", UNSET)

        from_claim = d.pop("from_claim", UNSET)

        adopt_in = cls(
            host=host,
            locator=locator,
            intent=intent,
            producer=producer,
            model=model,
            parent=parent,
            from_claim=from_claim,
        )

        return adopt_in
