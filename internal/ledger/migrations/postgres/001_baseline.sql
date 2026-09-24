-- +goose Up
-- WS6.3 baseline: the ledger table DDL exactly as Provision applied it
-- before migrations existed (the pre-WS6.3 shape), so tenants provisioned
-- before WS6.3 take this baseline as a no-op and record their version with
-- every row intact. Every statement is idempotent: a baseline must never
-- alter existing rows (Article V). Unqualified names resolve through the
-- schema-pinned search_path of the provisioning connection (D-31) —
-- Provision creates the tenant schema before running migrations so the
-- names cannot fall through to public.
--
-- The append-only guards (the RAISE trigger function and its triggers) and
-- the role grants are NOT migrations: they are Provision's owner-side
-- steps, re-applied idempotently on every provision, because they depend
-- on the application role name, which migrations as static files cannot
-- know.
CREATE TABLE IF NOT EXISTS nodes (
  seq       BIGSERIAL PRIMARY KEY,
  id        TEXT NOT NULL UNIQUE,
  kind      TEXT NOT NULL,
  prev      TEXT NOT NULL,
  envelope  BYTEA NOT NULL,
  statement BYTEA NOT NULL,
  created   TEXT NOT NULL,
  chain     TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS nodes_kind ON nodes(kind, seq);
CREATE TABLE IF NOT EXISTS head (
  one   INTEGER PRIMARY KEY CHECK (one = 1),
  seq   BIGINT NOT NULL,
  id    TEXT NOT NULL,
  chain TEXT NOT NULL
);
