package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"

	"github.com/lennardclaproth/ta11y/internal/connector"
)

// SQLXConnectorStore persists the MCP connector's OAuth clients, grants, codes and
// tokens. It satisfies the connector feature's storage contracts.
type SQLXConnectorStore struct {
	db           *DB
	clientsTable string
	grantsTable  string
	codesTable   string
	tokensTable  string
}

var (
	_ connector.CommandStore             = (*SQLXConnectorStore)(nil)
	_ connector.QueryStore               = (*SQLXConnectorStore)(nil)
	_ connector.ExpiredCredentialDeleter = (*SQLXConnectorStore)(nil)
)

// NewSQLXConnectorStore creates a connector store backed by SQLX.
func NewSQLXConnectorStore(db *DB) *SQLXConnectorStore {
	return &SQLXConnectorStore{
		db:           db,
		clientsTable: qualifyTable(SchemaAccount, TableOAuthClients),
		grantsTable:  qualifyTable(SchemaAccount, TableOAuthGrants),
		codesTable:   qualifyTable(SchemaAccount, TableOAuthCodes),
		tokensTable:  qualifyTable(SchemaAccount, TableOAuthTokens),
	}
}

// Do runs fn within a single database transaction.
func (s *SQLXConnectorStore) Do(ctx context.Context, fn func(txCtx context.Context) error) error {
	return s.db.WithTx(ctx, fn)
}

// clientRow is a client as stored: the redirect URIs are a Postgres text array.
type clientRow struct {
	ID           uuid.UUID      `db:"id"`
	Name         string         `db:"client_name"`
	RedirectURIs pq.StringArray `db:"redirect_uris"`
	CreatedAt    time.Time      `db:"created_at"`
}

// CreateClient inserts a registered client.
func (s *SQLXConnectorStore) CreateClient(ctx context.Context, client *connector.Client) error {
	query := s.db.Rebind(fmt.Sprintf(
		`INSERT INTO %s (id, client_name, redirect_uris, created_at) VALUES (?, ?, ?, ?)`,
		s.clientsTable,
	))
	_, err := s.db.GetExecutor(ctx).ExecContext(ctx, query,
		client.ID, client.Name, pq.StringArray(client.RedirectURIs), client.CreatedAt)
	return err
}

// GetClient returns a client, or nil when there is none with that id.
func (s *SQLXConnectorStore) GetClient(ctx context.Context, id uuid.UUID) (*connector.Client, error) {
	var row clientRow
	query := s.db.Rebind(fmt.Sprintf(
		`SELECT id, client_name, redirect_uris, created_at FROM %s WHERE id = ?`, s.clientsTable,
	))
	if err := sqlx.GetContext(ctx, s.db.GetExecutor(ctx), &row, query, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &connector.Client{
		ID:           row.ID,
		Name:         row.Name,
		RedirectURIs: []string(row.RedirectURIs),
		CreatedAt:    row.CreatedAt,
	}, nil
}

// CreateCode inserts an authorization code. Only its hash is stored.
func (s *SQLXConnectorStore) CreateCode(ctx context.Context, code *connector.AuthorizationCode) error {
	query := fmt.Sprintf(`
		INSERT INTO %s (code_hash, account_id, client_id, redirect_uri, code_challenge, scopes, resource, expires_at)
		VALUES (:code_hash, :account_id, :client_id, :redirect_uri, :code_challenge, :scopes, :resource, :expires_at)
	`, s.codesTable)
	_, err := sqlx.NamedExecContext(ctx, s.db.GetExecutor(ctx), query, code)
	return err
}

// ConsumeCode marks an unused code as used and returns it in the same statement, so two
// concurrent redemptions cannot both succeed. It returns nil for an unknown or used code.
func (s *SQLXConnectorStore) ConsumeCode(ctx context.Context, codeHash string, at time.Time) (*connector.AuthorizationCode, error) {
	var code connector.AuthorizationCode
	query := s.db.Rebind(fmt.Sprintf(`
		UPDATE %s SET consumed_at = ?
		WHERE code_hash = ? AND consumed_at IS NULL
		RETURNING code_hash, account_id, client_id, grant_id, redirect_uri, code_challenge, scopes, resource, expires_at, consumed_at
	`, s.codesTable))
	if err := sqlx.GetContext(ctx, s.db.GetExecutor(ctx), &code, query, at, codeHash); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &code, nil
}

// GetCode returns a code, used or not, or nil when no code has that hash.
func (s *SQLXConnectorStore) GetCode(ctx context.Context, codeHash string) (*connector.AuthorizationCode, error) {
	var code connector.AuthorizationCode
	query := s.db.Rebind(fmt.Sprintf(`
		SELECT code_hash, account_id, client_id, grant_id, redirect_uri, code_challenge, scopes, resource, expires_at, consumed_at
		FROM %s WHERE code_hash = ?
	`, s.codesTable))
	if err := sqlx.GetContext(ctx, s.db.GetExecutor(ctx), &code, query, codeHash); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &code, nil
}

// LinkCodeGrant records the grant a redeemed code produced.
func (s *SQLXConnectorStore) LinkCodeGrant(ctx context.Context, codeHash string, grantID uuid.UUID) error {
	query := s.db.Rebind(fmt.Sprintf(`UPDATE %s SET grant_id = ? WHERE code_hash = ?`, s.codesTable))
	_, err := s.db.GetExecutor(ctx).ExecContext(ctx, query, grantID, codeHash)
	return err
}

// UpsertGrant records consent for (account, client). A live grant for the pair keeps
// its id and takes the new scopes, so reconnecting a client does not list it twice.
func (s *SQLXConnectorStore) UpsertGrant(ctx context.Context, grant *connector.Grant) (uuid.UUID, error) {
	var id uuid.UUID
	query := s.db.Rebind(fmt.Sprintf(`
		INSERT INTO %s (id, account_id, client_id, scopes, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (account_id, client_id) WHERE revoked_at IS NULL
		DO UPDATE SET scopes = EXCLUDED.scopes, updated_at = EXCLUDED.updated_at
		RETURNING id
	`, s.grantsTable))
	err := sqlx.GetContext(ctx, s.db.GetExecutor(ctx), &id, query,
		grant.ID, grant.AccountID, grant.ClientID, grant.Scopes, grant.CreatedAt, grant.UpdatedAt)
	return id, err
}

// MarkClientPresented records when a client was first shown on the consent screen.
func (s *SQLXConnectorStore) MarkClientPresented(ctx context.Context, id uuid.UUID, at time.Time) error {
	query := s.db.Rebind(fmt.Sprintf(`UPDATE %s SET presented_at = ? WHERE id = ? AND presented_at IS NULL`, s.clientsTable))
	_, err := s.db.GetExecutor(ctx).ExecContext(ctx, query, at, id)
	return err
}

// TouchGrant records that a grant was used.
func (s *SQLXConnectorStore) TouchGrant(ctx context.Context, id uuid.UUID, at time.Time) error {
	query := s.db.Rebind(fmt.Sprintf(`UPDATE %s SET last_used_at = ? WHERE id = ?`, s.grantsTable))
	_, err := s.db.GetExecutor(ctx).ExecContext(ctx, query, at, id)
	return err
}

// RevokeGrant revokes a live grant of the account and every token issued under it. The
// account predicate keeps one account from disconnecting another's apps.
func (s *SQLXConnectorStore) RevokeGrant(ctx context.Context, accountID, grantID uuid.UUID, at time.Time) (int, error) {
	revoked := 0
	err := s.db.WithTx(ctx, func(txCtx context.Context) error {
		executor := s.db.GetExecutor(txCtx)
		grantQuery := s.db.Rebind(fmt.Sprintf(
			`UPDATE %s SET revoked_at = ?, updated_at = ? WHERE id = ? AND account_id = ? AND revoked_at IS NULL`,
			s.grantsTable,
		))
		res, err := executor.ExecContext(txCtx, grantQuery, at, at, grantID, accountID)
		if err != nil {
			return err
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return err
		}
		revoked = int(affected)
		if revoked == 0 {
			return nil
		}
		tokenQuery := s.db.Rebind(fmt.Sprintf(
			`UPDATE %s SET revoked_at = ? WHERE grant_id = ? AND revoked_at IS NULL`, s.tokensTable,
		))
		if _, err := executor.ExecContext(txCtx, tokenQuery, at, grantID); err != nil {
			return err
		}
		// A code the person approved before disconnecting must not reconnect the client.
		codeQuery := s.db.Rebind(fmt.Sprintf(`
			UPDATE %s c SET consumed_at = ?
			FROM %s g
			WHERE g.id = ? AND c.account_id = g.account_id AND c.client_id = g.client_id AND c.consumed_at IS NULL
		`, s.codesTable, s.grantsTable))
		_, err = executor.ExecContext(txCtx, codeQuery, at, grantID)
		return err
	})
	if err != nil {
		return 0, err
	}
	return revoked, nil
}

// CreateTokens inserts tokens. Only their hashes are stored.
func (s *SQLXConnectorStore) CreateTokens(ctx context.Context, tokens []*connector.Token) error {
	if len(tokens) == 0 {
		return nil
	}
	query := fmt.Sprintf(`
		INSERT INTO %s (id, grant_id, kind, token_hash, scopes, issued_at, expires_at, revoked_at)
		VALUES (:id, :grant_id, :kind, :token_hash, :scopes, :issued_at, :expires_at, :revoked_at)
	`, s.tokensTable)
	_, err := sqlx.NamedExecContext(ctx, s.db.GetExecutor(ctx), query, tokens)
	return err
}

// RevokeToken revokes one live token, returning 0 when it was already revoked.
func (s *SQLXConnectorStore) RevokeToken(ctx context.Context, id uuid.UUID, at time.Time) (int, error) {
	query := s.db.Rebind(fmt.Sprintf(`UPDATE %s SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`, s.tokensTable))
	res, err := s.db.GetExecutor(ctx).ExecContext(ctx, query, at, id)
	if err != nil {
		return 0, err
	}
	affected, err := res.RowsAffected()
	return int(affected), err
}

// tokenGrantRow flattens a token joined with its grant and client.
type tokenGrantRow struct {
	connector.Token
	GrantAccountID  uuid.UUID  `db:"g_account_id"`
	GrantClientID   uuid.UUID  `db:"g_client_id"`
	GrantScopes     string     `db:"g_scopes"`
	GrantCreatedAt  time.Time  `db:"g_created_at"`
	GrantUpdatedAt  time.Time  `db:"g_updated_at"`
	GrantLastUsedAt *time.Time `db:"g_last_used_at"`
	GrantRevokedAt  *time.Time `db:"g_revoked_at"`
	ClientName      string     `db:"c_client_name"`
}

// GetTokenGrant returns a token with its grant and client name, or nil when no token
// has that hash.
func (s *SQLXConnectorStore) GetTokenGrant(ctx context.Context, tokenHash string) (*connector.TokenGrant, error) {
	var row tokenGrantRow
	query := s.db.Rebind(fmt.Sprintf(`
		SELECT t.id, t.grant_id, t.kind, t.token_hash, t.scopes, t.issued_at, t.expires_at, t.revoked_at,
			g.account_id AS g_account_id, g.client_id AS g_client_id, g.scopes AS g_scopes,
			g.created_at AS g_created_at, g.updated_at AS g_updated_at,
			g.last_used_at AS g_last_used_at, g.revoked_at AS g_revoked_at,
			c.client_name AS c_client_name
		FROM %s t
		JOIN %s g ON g.id = t.grant_id
		JOIN %s c ON c.id = g.client_id
		WHERE t.token_hash = ?
	`, s.tokensTable, s.grantsTable, s.clientsTable))
	if err := sqlx.GetContext(ctx, s.db.GetExecutor(ctx), &row, query, tokenHash); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &connector.TokenGrant{
		Token: row.Token,
		Grant: connector.Grant{
			ID:         row.GrantID,
			AccountID:  row.GrantAccountID,
			ClientID:   row.GrantClientID,
			Scopes:     row.GrantScopes,
			CreatedAt:  row.GrantCreatedAt,
			UpdatedAt:  row.GrantUpdatedAt,
			LastUsedAt: row.GrantLastUsedAt,
			RevokedAt:  row.GrantRevokedAt,
		},
		ClientName: row.ClientName,
	}, nil
}

// ListConnectedApps returns the account's live grants with their client names, most
// recently created first.
func (s *SQLXConnectorStore) ListConnectedApps(ctx context.Context, accountID uuid.UUID) ([]connector.ConnectedApp, error) {
	type row struct {
		GrantID    uuid.UUID  `db:"id"`
		ClientID   uuid.UUID  `db:"client_id"`
		ClientName string     `db:"client_name"`
		Scopes     string     `db:"scopes"`
		CreatedAt  time.Time  `db:"created_at"`
		LastUsedAt *time.Time `db:"last_used_at"`
	}
	query := s.db.Rebind(fmt.Sprintf(`
		SELECT g.id, g.client_id, c.client_name, g.scopes, g.created_at, g.last_used_at
		FROM %s g
		JOIN %s c ON c.id = g.client_id
		WHERE g.account_id = ? AND g.revoked_at IS NULL
		ORDER BY g.created_at DESC
	`, s.grantsTable, s.clientsTable))
	var rows []row
	if err := sqlx.SelectContext(ctx, s.db.GetExecutor(ctx), &rows, query, accountID); err != nil {
		return nil, err
	}
	apps := make([]connector.ConnectedApp, 0, len(rows))
	for _, r := range rows {
		scopes, err := connector.ParseScopes(r.Scopes)
		if err != nil {
			return nil, fmt.Errorf("connector store: stored scopes of grant %s: %w", r.GrantID, err)
		}
		apps = append(apps, connector.ConnectedApp{
			GrantID:    r.GrantID,
			ClientID:   r.ClientID,
			ClientName: r.ClientName,
			Scopes:     scopes,
			CreatedAt:  r.CreatedAt,
			LastUsedAt: r.LastUsedAt,
		})
	}
	return apps, nil
}

// DeleteUnusedClients removes clients registered before the cutoff that no signed-in
// person ever saw on the consent screen and that never got a grant. Registration is
// open, so these are abandoned or bogus registrations. A client that was presented or
// connected stays, denied, revoked or not, so the id its app keeps reusing still works.
func (s *SQLXConnectorStore) DeleteUnusedClients(ctx context.Context, createdBefore time.Time) (int64, error) {
	query := s.db.Rebind(fmt.Sprintf(`
		DELETE FROM %s c
		WHERE c.created_at < ?
		  AND c.presented_at IS NULL
		  AND NOT EXISTS (SELECT 1 FROM %s g WHERE g.client_id = c.id)
	`, s.clientsTable, s.grantsTable))
	res, err := s.db.GetExecutor(ctx).ExecContext(ctx, query, createdBefore)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// DeleteExpiredCredentials removes codes and tokens that lapsed before the cutoff.
// Grants stay: they are the connected-app record and end only by revocation.
func (s *SQLXConnectorStore) DeleteExpiredCredentials(ctx context.Context, before time.Time) (int64, error) {
	var removed int64
	for _, table := range []string{s.codesTable, s.tokensTable} {
		query := s.db.Rebind(fmt.Sprintf(`DELETE FROM %s WHERE expires_at < ?`, table))
		res, err := s.db.GetExecutor(ctx).ExecContext(ctx, query, before)
		if err != nil {
			return removed, err
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return removed, err
		}
		removed += affected
	}
	return removed, nil
}
