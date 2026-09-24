#!/usr/bin/env python3
"""Normalize the frozen OpenAPI contract for openapi-python-client.

contracts/http/openapi.yaml is frozen (contracts-v0.4) and never modified. It
uses OpenAPI 3.1's boolean-schema shorthand for the FR-802 error details field
(`details: true`), which is semantically identical to the empty schema `{}` in
JSON Schema 2020-12 — both mean "any value". openapi-python-client 0.29.1
cannot parse the boolean form, so the regeneration pipeline (clients/regen.sh,
CI) runs this script first and generates from the normalized copy.

The rewrite is mechanical, position-aware and value-preserving: a boolean
schema (true) is rewritten to {} only where a schema is expected — schema
keywords inside schema objects, and the values of components/schemas. Scalar
booleans in non-schema positions (requestBody.required, parameters[].required,
schema `required` arrays, etc.) are untouched. Tracked upstream as the
contract-change issue referenced in clients/README.md.
"""

import sys

import yaml

# Schema keywords whose value is itself a schema (JSON Schema 2020-12 subset
# used by OpenAPI 3.1).
SCHEMA_KEYS = {
    "schema", "additionalProperties", "items", "not", "propertyNames",
    "contentSchema", "contains", "if", "then", "else",
    "unevaluatedItems", "unevaluatedProperties",
}

# Schema keywords whose value is a map of name -> schema.
SCHEMA_MAP_KEYS = {"properties", "patternProperties"}

# Schema keywords whose value is a list of schemas.
SCHEMA_LIST_KEYS = {"allOf", "anyOf", "oneOf", "prefixItems"}


def normalize_schema(schema):
    """Rewrite boolean schemas in schema position; recurse into schema keywords."""
    if schema is True:
        return {}
    if not isinstance(schema, dict):
        return schema
    out = {}
    for key, value in schema.items():
        if key in SCHEMA_KEYS:
            out[key] = normalize_schema(value)
        elif key in SCHEMA_MAP_KEYS and isinstance(value, dict):
            out[key] = {name: normalize_schema(sub) for name, sub in value.items()}
        elif key in SCHEMA_LIST_KEYS and isinstance(value, list):
            out[key] = [normalize_schema(item) for item in value]
        else:
            out[key] = walk(value)
    return out


def walk(node):
    """Walk the document; schemas live under components/schemas and schema keywords."""
    if isinstance(node, dict):
        out = {}
        for key, value in node.items():
            if key == "schemas" and isinstance(value, dict):
                # components/schemas: every value is a schema object.
                out[key] = {name: normalize_schema(sub) for name, sub in value.items()}
            elif key in SCHEMA_KEYS:
                out[key] = normalize_schema(value)
            else:
                out[key] = walk(value)
        return out
    if isinstance(node, list):
        return [walk(item) for item in node]
    return node


def main() -> int:
    if len(sys.argv) != 3:
        print(f"usage: {sys.argv[0]} <openapi.yaml> <normalized.yaml>", file=sys.stderr)
        return 2
    src, dst = sys.argv[1], sys.argv[2]
    with open(src, encoding="utf-8") as fh:
        doc = yaml.safe_load(fh)
    normalized = walk(doc)
    with open(dst, "w", encoding="utf-8") as fh:
        yaml.safe_dump(normalized, fh, sort_keys=False, allow_unicode=True)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
