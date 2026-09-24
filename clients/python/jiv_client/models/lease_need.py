# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import Any, Self, TypeVar

from attrs import define as _attrs_define

from ..types import UNSET, Unset

T = TypeVar("T", bound="LeaseNeed")


@_attrs_define
class LeaseNeed:
    """A lease-protected path class the intent will need.

    Attributes:
        path_class (str):
        ttl (str):
        path (str | Unset):
        holder (str | Unset):
        expires (str | Unset):
    """

    path_class: str
    ttl: str
    path: str | Unset = UNSET
    holder: str | Unset = UNSET
    expires: str | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        path_class = self.path_class

        ttl = self.ttl

        path = self.path

        holder = self.holder

        expires = self.expires

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "path_class": path_class,
                "ttl": ttl,
            }
        )
        if path is not UNSET:
            field_dict["path"] = path
        if holder is not UNSET:
            field_dict["holder"] = holder
        if expires is not UNSET:
            field_dict["expires"] = expires

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        d = dict(src_dict)
        path_class = d.pop("path_class")

        ttl = d.pop("ttl")

        path = d.pop("path", UNSET)

        holder = d.pop("holder", UNSET)

        expires = d.pop("expires", UNSET)

        lease_need = cls(
            path_class=path_class,
            ttl=ttl,
            path=path,
            holder=holder,
            expires=expires,
        )

        return lease_need
