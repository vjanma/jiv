# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from enum import StrEnum


class ClaimSummaryCoverage(StrEnum):
    EVENTS = "events"
    PARTIAL = "partial"
    TREE_ONLY = "tree-only"

    def __str__(self) -> str:
        return str(self.value)
