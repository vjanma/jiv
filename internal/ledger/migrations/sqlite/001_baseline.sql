-- +goose Up
-- WS6.3 baseline: the ledger schema exactly as Open applied it before
-- migrations existed, so ledgers created before WS6.3 take this baseline
-- as a no-op and record their version with every row intact (the
-- without-data-loss guarantee is proven in internal/ledger/migrate_test.go
-- against ledgers seeded with the pre-migration schema). Every statement
-- is idempotent: a baseline must never alter existing rows (Article V).
CREATE TABLE IF NOT EXISTS nodes (
  seq       INTEGER PRIMARY KEY AUTOINCREMENT,
  id        TEXT NOT NULL UNIQUE,
  kind      TEXT NOT NULL,
  prev      TEXT NOT NULL,
  envelope  BLOB NOT NULL,
  statement BLOB NOT NULL,
  created   TEXT NOT NULL,
  chain     TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS nodes_kind ON nodes(kind, seq);
CREATE TABLE IF NOT EXISTS head (
  one   INTEGER PRIMARY KEY CHECK (one = 1),
  seq   INTEGER NOT NULL,
  id    TEXT NOT NULL,
  chain TEXT NOT NULL
);
-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS nodes_no_update BEFORE UPDATE ON nodes BEGIN
  SELECT RAISE(ABORT, 'E_APPEND_ONLY: ledger rows are never modified (Article V)');
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS nodes_no_delete BEFORE DELETE ON nodes BEGIN
  SELECT RAISE(ABORT, 'E_APPEND_ONLY: ledger rows are never deleted; tombstones are new rows (Article V)');
END;
-- +goose StatementEnd
