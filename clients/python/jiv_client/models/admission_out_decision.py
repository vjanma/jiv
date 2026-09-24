# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from enum import StrEnum


class AdmissionOutDecision(StrEnum):
    ADMIT = "admit"
    DENY = "deny"
    ROUTE = "route"

    def __str__(self) -> str:
        return str(self.value)
