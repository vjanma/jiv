# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import Any, Self, TypeVar

from attrs import define as _attrs_define

from ..types import UNSET, Unset

T = TypeVar("T", bound="InitIn")


@_attrs_define
class InitIn:
    """Flags of `jiv init` (cmd/jiv/main.go runInit): principal, durable-ref, sign-policy, conformance.

    Attributes:
        principal (str | Unset):
        durable_ref (str | Unset):
        sign_policy (bool | Unset):
    """

    principal: str | Unset = UNSET
    durable_ref: str | Unset = UNSET
    sign_policy: bool | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        principal = self.principal

        durable_ref = self.durable_ref

        sign_policy = self.sign_policy

        field_dict: dict[str, Any] = {}

        field_dict.update({})
        if principal is not UNSET:
            field_dict["principal"] = principal
        if durable_ref is not UNSET:
            field_dict["durable_ref"] = durable_ref
        if sign_policy is not UNSET:
            field_dict["sign_policy"] = sign_policy

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        d = dict(src_dict)
        principal = d.pop("principal", UNSET)

        durable_ref = d.pop("durable_ref", UNSET)

        sign_policy = d.pop("sign_policy", UNSET)

        init_in = cls(
            principal=principal,
            durable_ref=durable_ref,
            sign_policy=sign_policy,
        )

        return init_in
