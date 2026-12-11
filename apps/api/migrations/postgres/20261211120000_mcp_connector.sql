-- +goose Up
-- +goose StatementBegin

-- ---------------------------------------------------------------------------
-- MCP connector [039]. ta11y is its own OAuth 2.1 authorization server for the
-- MCP endpoint, so ChatGPT, Claude and Claude Code can be added as connectors.
-- Like sessions, every credential is opaque and only its SHA-256 (lowercase
-- hex) is stored, so a leak of these tables yields nothing presentable.
-- ---------------------------------------------------------------------------

-- Dynamically registered (RFC 7591) public clients. Registration is open, so a
-- client says nothing about who may use it; a grant does.
CREATE TABLE account.oauth_clients (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    client_name   VARCHAR(200) NOT NULL,
    redirect_uris TEXT[]       NOT NULL,
    created_at    TIMESTAMPTZ  NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- A connected app: one account's consent for one client. Revoking it is what
-- the "Connected apps" page does, and it ends every token issued under it.
CREATE TABLE account.oauth_grants (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id   UUID        NOT NULL REFERENCES account.accounts(id) ON DELETE CASCADE,
    client_id    UUID        NOT NULL REFERENCES account.oauth_clients(id) ON DELETE CASCADE,
    scopes       TEXT        NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_used_at TIMESTAMPTZ,
    revoked_at   TIMESTAMPTZ
);

-- At most one live grant per account and client: reconnecting a client
-- updates its scopes instead of adding a second entry.
CREATE UNIQUE INDEX uq_oauth_grants_live
    ON account.oauth_grants (account_id, client_id) WHERE revoked_at IS NULL;

-- Single-use authorization codes bound to the PKCE challenge and redirect URI
-- they were issued for. redirect_uri is empty when the request named none.
-- grant_id records what a redeemed code produced, so presenting it again can
-- revoke that grant (RFC 6749 section 4.1.2).
CREATE TABLE account.oauth_codes (
    code_hash      CHAR(64)     PRIMARY KEY,
    account_id     UUID         NOT NULL REFERENCES account.accounts(id) ON DELETE CASCADE,
    client_id      UUID         NOT NULL REFERENCES account.oauth_clients(id) ON DELETE CASCADE,
    grant_id       UUID         REFERENCES account.oauth_grants(id) ON DELETE SET NULL,
    redirect_uri   TEXT         NOT NULL,
    code_challenge VARCHAR(128) NOT NULL,
    scopes         TEXT         NOT NULL,
    resource       TEXT         NOT NULL DEFAULT '',
    expires_at     TIMESTAMPTZ  NOT NULL,
    consumed_at    TIMESTAMPTZ
);

-- Access and refresh tokens. Refresh tokens rotate: a used one is revoked and
-- presenting it again revokes the whole grant.
CREATE TABLE account.oauth_tokens (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    grant_id   UUID        NOT NULL REFERENCES account.oauth_grants(id) ON DELETE CASCADE,
    kind       VARCHAR(8)  NOT NULL CHECK (kind IN ('access', 'refresh')),
    token_hash CHAR(64)    NOT NULL UNIQUE,
    scopes     TEXT        NOT NULL,
    issued_at  TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ
);

CREATE INDEX idx_oauth_tokens_grant ON account.oauth_tokens (grant_id);
CREATE INDEX idx_oauth_tokens_expires_at ON account.oauth_tokens (expires_at);
CREATE INDEX idx_oauth_codes_expires_at ON account.oauth_codes (expires_at);

-- Who set a transaction's tag: the person in the web app, or a connector. The
-- client is denormalised so the ledger can still name it after the client is
-- gone. Only the tag records this; ignore and purpose do not.
ALTER TABLE cashflow.transactions
    ADD COLUMN tag_source             VARCHAR(16)  NOT NULL DEFAULT 'user'
        CHECK (tag_source IN ('user', 'connector')),
    ADD COLUMN tag_source_client_id   UUID,
    ADD COLUMN tag_source_client_name VARCHAR(200);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE cashflow.transactions
    DROP COLUMN IF EXISTS tag_source_client_name,
    DROP COLUMN IF EXISTS tag_source_client_id,
    DROP COLUMN IF EXISTS tag_source;
DROP TABLE IF EXISTS account.oauth_tokens;
DROP TABLE IF EXISTS account.oauth_codes;
DROP TABLE IF EXISTS account.oauth_grants;
DROP TABLE IF EXISTS account.oauth_clients;

-- +goose StatementEnd
