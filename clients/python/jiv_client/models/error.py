# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from __future__ import annotations

from collections.abc import Mapping
from typing import Any, Self, TypeVar

from attrs import define as _attrs_define

from ..types import UNSET, Unset

T = TypeVar("T", bound="Error")


@_attrs_define
class Error:
    """A named, teaching error (FR-802): every field is user-visible. internal/errs.Error.

    Attributes:
        code (str): A stable named error, e.g. E_STALE, E_SELF_VERIFY, E_NOT_IMPLEMENTED.
        message (str):
        what_failed (str | Unset):
        why (str | Unset):
        example (str | Unset):
        details (Any | Unset):
    """

    code: str
    message: str
    what_failed: str | Unset = UNSET
    why: str | Unset = UNSET
    example: str | Unset = UNSET
    details: Any | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        code = self.code

        message = self.message

        what_failed = self.what_failed

        why = self.why

        example = self.example

        details = self.details

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "code": code,
                "message": message,
            }
        )
        if what_failed is not UNSET:
            field_dict["what_failed"] = what_failed
        if why is not UNSET:
            field_dict["why"] = why
        if example is not UNSET:
            field_dict["example"] = example
        if details is not UNSET:
            field_dict["details"] = details

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        d = dict(src_dict)
        code = d.pop("code")

        message = d.pop("message")

        what_failed = d.pop("what_failed", UNSET)

        why = d.pop("why", UNSET)

        example = d.pop("example", UNSET)

        details = d.pop("details", UNSET)

        error = cls(
            code=code,
            message=message,
            what_failed=what_failed,
            why=why,
            example=example,
            details=details,
        )

        return error
