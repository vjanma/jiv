# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import Any, Self, TypeVar

from attrs import define as _attrs_define

T = TypeVar("T", bound="ModelAsserted")


@_attrs_define
class ModelAsserted:
    """The producer's asserted model family, id and version (assertion, not attestation).

    Attributes:
        family (str):
        id (str):
        version (str):
    """

    family: str
    id: str
    version: str

    def to_dict(self) -> dict[str, Any]:
        family = self.family

        id = self.id

        version = self.version

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "family": family,
                "id": id,
                "version": version,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        d = dict(src_dict)
        family = d.pop("family")

        id = d.pop("id")

        version = d.pop("version")

        model_asserted = cls(
            family=family,
            id=id,
            version=version,
        )

        return model_asserted
