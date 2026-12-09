-- +goose Up
-- +goose StatementBegin

-- Mirror of migrations/postgres/20261209120000_listings_sync_recovery.sql. See there
-- for the sync cooldown, the stale-lock column and the single-instance assumption
-- behind the reset. SQLite has no schemas, so marketdata.listings is the bare
-- listings table, the flag is an integer, and each column needs its own ALTER.
ALTER TABLE listings ADD COLUMN sync_failed_at DATETIME;
ALTER TABLE listings ADD COLUMN sync_started_at DATETIME;

UPDATE listings
SET syncing = 0, updated_at = CURRENT_TIMESTAMP
WHERE syncing = 1;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

-- The reset is not undone: which listings were stuck is not recorded, and
-- setting the flag again would only block their price syncs.
ALTER TABLE listings DROP COLUMN sync_started_at;
ALTER TABLE listings DROP COLUMN sync_failed_at;

-- +goose StatementEnd
