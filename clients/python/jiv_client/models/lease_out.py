# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import Any, Self, TypeVar

from attrs import define as _attrs_define

T = TypeVar("T", bound="LeaseOut")


@_attrs_define
class LeaseOut:
    """
    Attributes:
        lease (str):
        path (str):
        path_class (str):
        expires (str):
        state (str):
    """

    lease: str
    path: str
    path_class: str
    expires: str
    state: str

    def to_dict(self) -> dict[str, Any]:
        lease = self.lease

        path = self.path

        path_class = self.path_class

        expires = self.expires

        state = self.state

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "lease": lease,
                "path": path,
                "path_class": path_class,
                "expires": expires,
                "state": state,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        d = dict(src_dict)
        lease = d.pop("lease")

        path = d.pop("path")

        path_class = d.pop("path_class")

        expires = d.pop("expires")

        state = d.pop("state")

        lease_out = cls(
            lease=lease,
            path=path,
            path_class=path_class,
            expires=expires,
            state=state,
        )

        return lease_out
