#!/usr/bin/env bash
# Regenerates the TypeScript client from the FROZEN contract
# (contracts/http/openapi.yaml). Generated code is never hand-edited: this
# script is the only path that produces clients/typescript/src/generated.
# It replaces the output directory wholesale, so a contract change that
# removes a schema or endpoint leaves no stale file behind, and stamps every
# generated file with the DO-NOT-EDIT banner (hey-api's own banner is
# hardcoded; the pipeline owns the final header). CI runs this script and
# fails on git drift — see clients/README.md.
set -euo pipefail

root="$(git rev-parse --show-toplevel)"
cd "$root/clients/typescript"

out="$root/clients/typescript/src/generated"
rm -rf "$out"
npx openapi-ts -i ../../contracts/http/openapi.yaml -o "$out"

find "$out" -type f \( -name '*.ts' -o -name '*.mts' \) -print0 |
  while IFS= read -r -d '' file; do
    printf '%s\n%s\n' \
      '/* DO NOT EDIT — generated from contracts/http/openapi.yaml (contracts-v0.4) by @hey-api/openapi-ts via clients/typescript/regen.sh; run that script to regenerate. */' \
      "$(cat "$file")" > "$file"
  done

echo "TypeScript client regenerated in $out"
