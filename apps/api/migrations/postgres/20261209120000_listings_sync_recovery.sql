-- +goose Up
-- +goose StatementBegin

-- ---------------------------------------------------------------------------
-- Listing price-sync recovery [005].
--
-- sync_failed_at records when the last sync's provider fetch or insert failed.
-- A listing is not synced again until a cooldown has passed, so a rejected key
-- or a rate limit does not spend provider quota on every read. A successful
-- sync clears it.
--
-- sync_started_at records when the current sync lock was taken. A lock older
-- than the stale-lock timeout is taken over by the next sync, so a process
-- killed mid-sync no longer leaves the listing syncing forever. It is its own
-- column rather than updated_at because every sync attempt touches updated_at
-- (should_accumulate) just before it tries the lock.
--
-- The reset below releases listings a portfolio rebuild left stuck: it used to
-- run the sync inside its own transaction and commit syncing = TRUE after the
-- lock release on another connection had timed out. It assumes a single
-- instance, where migrations run before the app serves anything; a sync another
-- instance has in flight would lose its lock, and the stale-lock timeout covers
-- any lock this misses.
-- ---------------------------------------------------------------------------
ALTER TABLE marketdata.listings
    ADD COLUMN sync_failed_at  TIMESTAMPTZ,
    ADD COLUMN sync_started_at TIMESTAMPTZ;

UPDATE marketdata.listings
SET syncing = FALSE, updated_at = CURRENT_TIMESTAMP
WHERE syncing = TRUE;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

-- The reset is not undone: which listings were stuck is not recorded, and
-- setting the flag again would only block their price syncs.
ALTER TABLE marketdata.listings
    DROP COLUMN IF EXISTS sync_started_at,
    DROP COLUMN IF EXISTS sync_failed_at;

-- +goose StatementEnd
