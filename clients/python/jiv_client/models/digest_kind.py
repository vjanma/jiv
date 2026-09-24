# DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.
from enum import StrEnum


class DigestKind(StrEnum):
    BLAKE3 = "blake3"
    GIT_COMMIT_SHA1 = "git-commit-sha1"
    GIT_COMMIT_SHA256 = "git-commit-sha256"
    GIT_TREE_SHA1 = "git-tree-sha1"
    GIT_TREE_SHA256 = "git-tree-sha256"
    SHA256 = "sha256"

    def __str__(self) -> str:
        return str(self.value)
