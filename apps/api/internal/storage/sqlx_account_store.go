package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"

	"github.com/lennardclaproth/ta11y/internal/account"
	"github.com/lennardclaproth/ta11y/internal/importer"
)

// SQLXAccountStore persists and reads account records. It satisfies the account
// feature's storage contracts (create, and query existence/lookup).
type SQLXAccountStore struct {
	db        *DB
	tableName string
}

var (
	_ account.CommandStore = (*SQLXAccountStore)(nil)
	_ account.QueryStore   = (*SQLXAccountStore)(nil)
)

// NewSQLXAccountStore creates an account store backed by SQLX.
func NewSQLXAccountStore(db *DB) *SQLXAccountStore {
	return &SQLXAccountStore{
		db:        db,
		tableName: qualifyTable(SchemaAccount, TableAccounts),
	}
}

// Create inserts a new account row, mapping a unique-constraint violation to
// account.ErrAccountAlreadyExists.
func (s *SQLXAccountStore) Create(ctx context.Context, acc *account.Account) error {
	query := fmt.Sprintf(`
		INSERT INTO %s (id, external_id, name, email, admin, created_at, updated_at)
		VALUES (:id, :external_id, :name, :email, :admin, :created_at, :updated_at)
	`, s.tableName)
	if _, err := sqlx.NamedExecContext(ctx, s.db.GetExecutor(ctx), query, acc); err != nil {
		if isUniqueViolation(err) {
			return account.ErrAccountAlreadyExists
		}
		return err
	}
	return nil
}

// SetEmail attaches an email to an existing account, mapping a unique-constraint
// violation to account.ErrAccountAlreadyExists.
func (s *SQLXAccountStore) SetEmail(ctx context.Context, id uuid.UUID, email string) error {
	query := s.db.Rebind(fmt.Sprintf(`UPDATE %s SET email = ?, updated_at = ? WHERE id = ?`, s.tableName))
	if _, err := s.db.GetExecutor(ctx).ExecContext(ctx, query, email, time.Now().UTC(), id); err != nil {
		if isUniqueViolation(err) {
			return account.ErrAccountAlreadyExists
		}
		return err
	}
	return nil
}

// Delete erases the account row, which cascades to its sessions, identities, OAuth
// grants and tokens, the cashflow, portfolio and assets projections with everything under
// them, and the wealth goal. Two tables only lose their account link on delete — import
// records and portfolio transactions (an imported trade goes with its import, a manual one
// would stay) — so both are removed first, in the same transaction. It returns the stored
// uploads of imports that had not finished: those files are only removed once processed.
func (s *SQLXAccountStore) Delete(ctx context.Context, id uuid.UUID) ([]string, error) {
	var uploads []string
	err := s.db.WithTx(ctx, func(ctx context.Context) error {
		exec := s.db.GetExecutor(ctx)
		unfinished := s.db.Rebind(fmt.Sprintf(`SELECT path FROM %s WHERE account_id = ? AND status IN (?, ?) AND path <> ''`,
			qualifyTable(SchemaImports, TableImports)))
		if err := sqlx.SelectContext(ctx, exec, &uploads, unfinished, id, importer.ImportStatusPending, importer.ImportStatusProcessing); err != nil {
			return fmt.Errorf("unfinished uploads: %w", err)
		}
		for _, tbl := range []string{
			qualifyTable(SchemaPortfolio, TableTransactions),
			qualifyTable(SchemaImports, TableImports),
		} {
			query := s.db.Rebind(fmt.Sprintf(`DELETE FROM %s WHERE account_id = ?`, tbl))
			if _, err := exec.ExecContext(ctx, query, id); err != nil {
				return fmt.Errorf("delete from %s: %w", tbl, err)
			}
		}
		res, err := exec.ExecContext(ctx, s.db.Rebind(fmt.Sprintf(`DELETE FROM %s WHERE id = ?`, s.tableName)), id)
		if err != nil {
			return fmt.Errorf("delete account: %w", err)
		}
		if n, err := res.RowsAffected(); err == nil && n == 0 {
			return account.ErrAccountNotFound
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return uploads, nil
}

// GetByID returns one account by ID, or account.ErrAccountNotFound when absent.
func (s *SQLXAccountStore) GetByID(ctx context.Context, id uuid.UUID) (*account.Account, error) {
	var acc account.Account
	query := s.db.Rebind(fmt.Sprintf(`SELECT id, external_id, name, email, admin, created_at, updated_at FROM %s WHERE id = ?`, s.tableName))
	if err := sqlx.GetContext(ctx, s.db.GetExecutor(ctx), &acc, query, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, account.ErrAccountNotFound
		}
		return nil, err
	}
	return &acc, nil
}

// GetByEmail returns one account by email, matched case-insensitively against the
// LOWER(email) unique index, or account.ErrAccountNotFound when absent.
func (s *SQLXAccountStore) GetByEmail(ctx context.Context, email string) (*account.Account, error) {
	var acc account.Account
	query := s.db.Rebind(fmt.Sprintf(`SELECT id, external_id, name, email, admin, created_at, updated_at FROM %s WHERE LOWER(email) = ?`, s.tableName))
	if err := sqlx.GetContext(ctx, s.db.GetExecutor(ctx), &acc, query, strings.ToLower(strings.TrimSpace(email))); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, account.ErrAccountNotFound
		}
		return nil, err
	}
	return &acc, nil
}

// List returns all accounts ordered by creation time (oldest first).
func (s *SQLXAccountStore) List(ctx context.Context) ([]*account.Account, error) {
	var accounts []*account.Account
	query := fmt.Sprintf(`SELECT id, external_id, name, email, admin, created_at, updated_at FROM %s ORDER BY created_at ASC`, s.tableName)
	if err := sqlx.SelectContext(ctx, s.db.GetExecutor(ctx), &accounts, query); err != nil {
		return nil, err
	}
	return accounts, nil
}

// Exists reports whether an account with the given ID exists.
func (s *SQLXAccountStore) Exists(ctx context.Context, id uuid.UUID) (bool, error) {
	var exists bool
	query := s.db.Rebind(fmt.Sprintf(`SELECT EXISTS(SELECT 1 FROM %s WHERE id = ?)`, s.tableName))
	if err := sqlx.GetContext(ctx, s.db.GetExecutor(ctx), &exists, query, id); err != nil {
		return false, err
	}
	return exists, nil
}
