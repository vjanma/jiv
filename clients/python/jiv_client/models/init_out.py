# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, Self, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..types import UNSET, Unset

if TYPE_CHECKING:
    from ..models.init_out_policy import InitOutPolicy


T = TypeVar("T", bound="InitOut")


@_attrs_define
class InitOut:
    """Bootstrap result (internal/repo.Init's output map).

    Attributes:
        root (str):
        ledger (str):
        principal (str):
        durable_ref (str):
        created (list[str]):
        policy (InitOutPolicy): The effective policy; {ref, source} or {error} when loading failed.
        policy_signed (str | Unset): Path of the signed policy signature file
    """

    root: str
    ledger: str
    principal: str
    durable_ref: str
    created: list[str]
    policy: InitOutPolicy
    policy_signed: str | Unset = UNSET
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        root = self.root

        ledger = self.ledger

        principal = self.principal

        durable_ref = self.durable_ref

        created = self.created

        policy = self.policy.to_dict()

        policy_signed = self.policy_signed

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "root": root,
                "ledger": ledger,
                "principal": principal,
                "durable_ref": durable_ref,
                "created": created,
                "policy": policy,
            }
        )
        if policy_signed is not UNSET:
            field_dict["policy_signed"] = policy_signed

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        from ..models.init_out_policy import InitOutPolicy

        d = dict(src_dict)
        root = d.pop("root")

        ledger = d.pop("ledger")

        principal = d.pop("principal")

        durable_ref = d.pop("durable_ref")

        created = cast(list[str], d.pop("created"))

        policy = InitOutPolicy.from_dict(d.pop("policy"))

        policy_signed = d.pop("policy_signed", UNSET)

        init_out = cls(
            root=root,
            ledger=ledger,
            principal=principal,
            durable_ref=durable_ref,
            created=created,
            policy=policy,
            policy_signed=policy_signed,
        )

        init_out.additional_properties = d
        return init_out

    @property
    def additional_keys(self) -> list[str]:
        return list(self.additional_properties.keys())

    def __getitem__(self, key: str) -> Any:
        return self.additional_properties[key]

    def __setitem__(self, key: str, value: Any) -> None:
        self.additional_properties[key] = value

    def __delitem__(self, key: str) -> None:
        del self.additional_properties[key]

    def __contains__(self, key: str) -> bool:
        return key in self.additional_properties
