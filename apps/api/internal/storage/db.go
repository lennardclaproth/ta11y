package storage

import (
	"context"
	"fmt"

	"github.com/jmoiron/sqlx"

	_ "github.com/lib/pq"
	"go.elastic.co/apm/module/apmsql/v2"
	_ "go.elastic.co/apm/module/apmsql/v2/pq"
)

// driverName is the database/sql driver every connection uses: Postgres is the only
// supported database.
const driverName = "postgres"

const (
	SchemaVendors    = "vendor"
	SchemaCashflow   = "cashflow"
	SchemaPortfolio  = "portfolio"
	SchemaAccount    = "account"
	SchemaImports    = "import"
	SchemaMarketData = "marketdata"
	SchemaAssets     = "assets"
	SchemaWealthGoal = "wealthgoal"
)

const (
	TableVendors         = "vendors"
	TableTransactions    = "transactions"
	TableIgnoreRules     = "ignore_rules"
	TableImports         = "imports"
	TableListings        = "listings"
	TableEOD             = "eods"
	TableEODUploads      = "eod_uploads"
	TableProviders       = "providers"
	TableProviderListing = "provider_listings"
	TableCatalogueSyncs  = "catalogue_syncs"
	TableAccounts        = "accounts"
	TableIdentities      = "identities"
	TableSessions        = "sessions"
	TableOAuthClients    = "oauth_clients"
	TableOAuthGrants     = "oauth_grants"
	TableOAuthCodes      = "oauth_codes"
	TableOAuthTokens     = "oauth_tokens" //nolint:gosec // a table name, not a credential
	TablePositions       = "positions"
	TablePosSnapshots    = "position_snapshots"
	TablePortSnapshots   = "portfolio_snapshots"
	TableAssetClasses    = "classes"
	TableAssetItems      = "items"
	TableAssetMutations  = "mutations"
	TableAssetPurchases  = "purchases"
	TableAssetSnapshot   = "snapshots"
	TableWealthGoals     = "goals"

	TableRecurringItems      = "recurring_items"
	TableRecurringLinks      = "recurring_links"
	TableRecurringDismissals = "recurring_dismissals"
)

type DB struct {
	*sqlx.DB
}

type txContextKey struct{}

var transactionContextKey = txContextKey{}

func NewDB(connStr string) *DB {
	db, err := apmsql.Open(driverName, connStr)
	if err != nil {
		panic(fmt.Errorf("db: failed to open connection to database: %w", err))
	}
	return &DB{DB: sqlx.NewDb(db, driverName)}
}

func qualifyTable(schema, table string) string {
	return fmt.Sprintf("%s.%s", schema, table)
}

func (db *DB) GetExecutor(ctx context.Context) sqlx.ExtContext {
	tx, ok := ctx.Value(transactionContextKey).(*sqlx.Tx)
	if ok {
		return tx
	}
	return db
}

// WithTx executes fn in a database transaction and commits when fn returns nil.
func (db *DB) WithTx(ctx context.Context, fn func(ctx context.Context) error) error {
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("db: begin tx: %w", err)
	}

	ctxTx := context.WithValue(ctx, transactionContextKey, tx)
	if err := fn(ctxTx); err != nil {
		if rollbackErr := tx.Rollback(); rollbackErr != nil {
			return fmt.Errorf("db: rollback tx: %w (original error: %w)", rollbackErr, err)
		}
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("db: commit tx: %w", err)
	}
	return nil
}
