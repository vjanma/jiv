#!/usr/bin/env bash
# Regenerates the Python client from the FROZEN contract
# (contracts/http/openapi.yaml). Generated code is never hand-edited: this
# script is the only path that produces clients/python/jiv_client.
#
# Two mechanical steps stand between the contract and the generator:
#   1. normalize_contract.py rewrites OpenAPI 3.1 boolean schemas (`details:
#      true`) to the equivalent empty schema ({}) — openapi-python-client
#      0.29.x cannot parse the boolean form. Semantics are unchanged; tracked
#      upstream as the contract-change issue referenced in clients/README.md.
#   2. every generated file is stamped with a DO-NOT-EDIT banner, so the
#      committed header travels with the pipeline rather than by hand edits.
#
# CI runs this script and fails on git drift — see clients/README.md.
set -euo pipefail

root="$(git rev-parse --show-toplevel)"
cd "$root/clients/python"

norm="$(mktemp)"
python3 normalize_contract.py "$root/contracts/http/openapi.yaml" "$norm"

out="$root/clients/python/jiv_client"
rm -rf "$out"
RUFF_CACHE_DIR="$(mktemp -d)" openapi-python-client generate \
  --path "$norm" \
  --output-path "$out" \
  --meta none \
  --config config.json
rm -f "$norm"

# py.typed marks the package as type-checked for mypy/pyright consumers.
touch "$out/py.typed"

find "$out" -type f -name '*.py' -print0 |
  while IFS= read -r -d '' file; do
    sed -i '1i # DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by openapi-python-client via clients/python/regen.sh; run that script to regenerate.' "$file"
  done

echo "Python client regenerated in $out"
