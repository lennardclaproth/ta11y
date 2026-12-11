//go:build integration

package integration

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lennardclaproth/ta11y/internal/account"
	"github.com/lennardclaproth/ta11y/internal/auth"
	"github.com/lennardclaproth/ta11y/internal/cashflow"
	"github.com/lennardclaproth/ta11y/internal/importer"
	"github.com/lennardclaproth/ta11y/internal/money"
	"github.com/lennardclaproth/ta11y/internal/portfolio"
	"github.com/lennardclaproth/ta11y/internal/storage"
	"github.com/lennardclaproth/ta11y/internal/vendor"
)

// Erasure on request must leave nothing linked to the person behind. Import records are
// the one table whose foreign key only nulls the link, so they are checked explicitly,
// along with a cascaded table on each side: the ledger and the sessions.
func TestAccountDeleteErasesEverythingHeldForTheAccount(t *testing.T) {
	db := newTestDB(t)
	ctx := t.Context()
	now := time.Now().UTC()

	gone := seedLedgerAccount(t, db, "gone@example.com")
	kept := seedLedgerAccount(t, db, "kept@example.com")
	// Each needs its own checksum: the shared seedTransaction leaves it empty, which the
	// unique dedup index lets through only once.
	for _, owner := range []uuid.UUID{gone, kept} {
		tx := &cashflow.Transaction{
			ID: uuid.New(), AccountID: owner, Description: "groceries", Source: "manual",
			Direction: cashflow.CashOut, AmountCents: money.Price(1000), Date: now,
			Checksum: uuid.NewString(), CreatedAt: now, UpdatedAt: now,
		}
		if _, err := storage.NewSQLXCashflowStore(db).CreateTransactions(ctx, []*cashflow.Transaction{tx}); err != nil {
			t.Fatalf("create transaction: %v", err)
		}
	}

	v := &vendor.Vendor{ID: uuid.New(), Name: vendor.VendorING, Active: true, Type: vendor.VendorTypeBank, CreatedAt: now, UpdatedAt: now}
	if err := storage.NewSQLXVendorStore(db).Create(ctx, v); err != nil {
		t.Fatalf("create vendor: %v", err)
	}
	imports := storage.NewSQLXImporterStore(db)
	for _, owner := range []uuid.UUID{gone, kept} {
		imp := &importer.Import{
			ID: uuid.New(), Type: importer.ImportTypeCashflow, VendorID: v.ID, AccountID: &owner,
			Path: "statement.csv", Status: importer.ImportStatusCompleted, CreatedAt: now, UpdatedAt: now,
		}
		if err := imports.Create(ctx, imp); err != nil {
			t.Fatalf("create import: %v", err)
		}
	}
	// An upload not processed yet still has its file; only it comes back to be removed.
	queued := &importer.Import{
		ID: uuid.New(), Type: importer.ImportTypeCashflow, VendorID: v.ID, AccountID: &gone,
		Path: "uploads/queued.csv", Status: importer.ImportStatusPending, CreatedAt: now, UpdatedAt: now,
	}
	if err := imports.Create(ctx, queued); err != nil {
		t.Fatalf("create queued import: %v", err)
	}

	// A manual trade has no import to cascade with, and its account link is only nulled.
	symbol := "VWRL"
	trade := &portfolio.Transaction{
		ID: uuid.New(), AccountID: &gone, Origin: portfolio.TransactionOriginManual, Source: "manual",
		OccurredAt: now, Symbol: &symbol, Description: "manual buy", Type: portfolio.TxBuy,
		Quantity: 1, UnitPrice: money.Price(10000), AmountCents: money.Price(10000),
		Checksum: uuid.NewString(), CreatedAt: now, UpdatedAt: now,
	}
	if err := storage.NewSQLXPortfolioStore(db).CreateTransaction(ctx, trade); err != nil {
		t.Fatalf("create manual trade: %v", err)
	}

	session := &auth.Session{ID: uuid.New(), AccountID: gone, TokenHash: uuid.NewString()[:32] + uuid.NewString()[:32], IssuedAt: now, ExpiresAt: now.Add(time.Hour), LastSeenAt: now}
	if err := storage.NewSQLXAuthStore(db).CreateSession(ctx, session); err != nil {
		t.Fatalf("create session: %v", err)
	}

	accounts := storage.NewSQLXAccountStore(db)
	uploads, err := accounts.Delete(ctx, gone)
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(uploads) != 1 || uploads[0] != queued.Path {
		t.Fatalf("uploads = %v, want [%s]", uploads, queued.Path)
	}

	if _, err := accounts.GetByID(ctx, gone); !errors.Is(err, account.ErrAccountNotFound) {
		t.Fatalf("get deleted account: err = %v, want ErrAccountNotFound", err)
	}
	for _, tbl := range []string{
		table(storage.SchemaImports, storage.TableImports),
		"cashflow.transactions",
		"portfolio.transactions",
		"account.sessions",
	} {
		if n := countRows(t, db, tbl, gone); n != 0 {
			t.Errorf("%s: %d rows left for the deleted account, want 0", tbl, n)
		}
	}
	var orphans int
	if err := db.GetContext(ctx, &orphans, `SELECT COUNT(*) FROM import.imports WHERE account_id IS NULL`); err != nil {
		t.Fatalf("count orphaned imports: %v", err)
	}
	if orphans != 0 {
		t.Errorf("orphaned imports = %d, want 0", orphans)
	}
	var orphanTrades int
	if err := db.GetContext(ctx, &orphanTrades, `SELECT COUNT(*) FROM portfolio.transactions WHERE account_id IS NULL`); err != nil {
		t.Fatalf("count orphaned trades: %v", err)
	}
	if orphanTrades != 0 {
		t.Errorf("orphaned portfolio transactions = %d, want 0", orphanTrades)
	}

	if n := countRows(t, db, "cashflow.transactions", kept); n != 1 {
		t.Errorf("other account's transactions = %d, want 1", n)
	}
	if n := countRows(t, db, table(storage.SchemaImports, storage.TableImports), kept); n != 1 {
		t.Errorf("other account's imports = %d, want 1", n)
	}

	if _, err := accounts.Delete(ctx, gone); !errors.Is(err, account.ErrAccountNotFound) {
		t.Fatalf("second delete: err = %v, want ErrAccountNotFound", err)
	}
}
