-- +goose Up
-- +goose StatementBegin

-- MCP connector [039]: when a client was first shown to a signed-in person on the
-- consent screen. The sweep of unused registrations keeps such a client even when the
-- person denied or abandoned the connection, because AI apps keep reusing their
-- client_id and an unknown one leaves them stuck on an error page.
ALTER TABLE account.oauth_clients ADD COLUMN presented_at TIMESTAMPTZ;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE account.oauth_clients DROP COLUMN IF EXISTS presented_at;

-- +goose StatementEnd
