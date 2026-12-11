//go:build integration

package integration

import (
	"context"
	"errors"
	"iter"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lennardclaproth/ta11y/internal/date"
	"github.com/lennardclaproth/ta11y/internal/marketdata"
	"github.com/lennardclaproth/ta11y/internal/portfolio"
	"github.com/lennardclaproth/ta11y/internal/storage"
)

func createSyncableListing(t *testing.T, store *storage.SQLXMarketDataStore, isin string) *marketdata.Listing {
	t.Helper()
	ctx := context.Background()
	listing := &marketdata.Listing{ID: uuid.New(), Symbol: "TDT.AS", Name: "VanEck AEX", Source: marketdata.SourceMarketStack, ISIN: &isin}
	if err := store.Create(ctx, listing); err != nil {
		t.Fatalf("create listing: %v", err)
	}
	if err := store.ShouldAccumulate(ctx, listing.ID, true); err != nil {
		t.Fatalf("should accumulate: %v", err)
	}
	return listing
}

func reloadListing(t *testing.T, store *storage.SQLXMarketDataStore, id uuid.UUID) *marketdata.Listing {
	t.Helper()
	listing, err := store.Get(context.Background(), id)
	if err != nil || listing == nil {
		t.Fatalf("reload listing: %v (found %v)", err, listing != nil)
	}
	return listing
}

func TestSyncLockIsTakenOverOnceStale(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	store := storage.NewSQLXMarketDataStore(db)
	listing := createSyncableListing(t, store, "NL0009272749")

	if _, acquired, err := store.TryAcquireSyncLock(ctx, listing.ID); err != nil || !acquired {
		t.Fatalf("want the free lock taken, acquired %v, err %v", acquired, err)
	}
	if _, acquired, err := store.TryAcquireSyncLock(ctx, listing.ID); err != nil || acquired {
		t.Fatalf("want a fresh lock honoured, acquired %v, err %v", acquired, err)
	}

	// The first sync outlives SyncLockStaleAfter: its lock reads as taken that long ago.
	staleLock := time.Now().UTC().Add(-marketdata.SyncLockStaleAfter - time.Minute).Truncate(time.Microsecond)
	if _, err := db.ExecContext(ctx, db.Rebind(`UPDATE `+table(storage.SchemaMarketData, storage.TableListings)+` SET sync_started_at = ? WHERE id = ?`), staleLock, listing.ID); err != nil {
		t.Fatalf("age the lock: %v", err)
	}
	takenOver, acquired, err := store.TryAcquireSyncLock(ctx, listing.ID)
	if err != nil || !acquired {
		t.Fatalf("want a stale lock taken over, acquired %v, err %v", acquired, err)
	}

	// The slow sync finishing must not release the lock of the sync that took over.
	if err := store.ReleaseSyncLock(ctx, listing.ID, staleLock); err != nil {
		t.Fatalf("release the stale lock: %v", err)
	}
	if got := reloadListing(t, store, listing.ID); !got.Syncing || got.SyncStartedAt == nil {
		t.Fatalf("want the taken-over lock kept, syncing %v started %v", got.Syncing, got.SyncStartedAt)
	}

	if err := store.ReleaseSyncLock(ctx, listing.ID, takenOver); err != nil {
		t.Fatalf("release: %v", err)
	}
	got := reloadListing(t, store, listing.ID)
	if got.Syncing || got.SyncStartedAt != nil {
		t.Fatalf("want the lock cleared on release, syncing %v started %v", got.Syncing, got.SyncStartedAt)
	}
}

// A listing a rebuild left stuck before sync_started_at existed has syncing set and no
// start time; it must not stay locked.
func TestSyncLockWithoutAStartTimeIsTakenOver(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	store := storage.NewSQLXMarketDataStore(db)
	listing := createSyncableListing(t, store, "NL0009272749")
	if _, err := db.ExecContext(ctx, db.Rebind(`UPDATE `+table(storage.SchemaMarketData, storage.TableListings)+` SET syncing = ? WHERE id = ?`), true, listing.ID); err != nil {
		t.Fatalf("mark stuck: %v", err)
	}

	if _, acquired, err := store.TryAcquireSyncLock(ctx, listing.ID); err != nil || !acquired {
		t.Fatalf("want the stuck lock taken over, acquired %v, err %v", acquired, err)
	}
}

func TestSyncFailureIsRecordedAndClearedBySuccess(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	store := storage.NewSQLXMarketDataStore(db)
	listing := createSyncableListing(t, store, "NL0009272749")

	failed := time.Now().UTC().Truncate(time.Second)
	if err := store.MarkSyncFailed(ctx, listing.ID, failed); err != nil {
		t.Fatalf("mark failed: %v", err)
	}
	got := reloadListing(t, store, listing.ID)
	if got.SyncFailedAt == nil || !got.SyncFailedAt.Equal(failed) {
		t.Fatalf("want sync_failed_at %v, got %v", failed, got.SyncFailedAt)
	}

	end := date.StartOfDayUTC(time.Now())
	if err := store.SetAccumulatedRange(ctx, listing.ID, nil, &end); err != nil {
		t.Fatalf("set range: %v", err)
	}
	if got := reloadListing(t, store, listing.ID); got.SyncFailedAt != nil {
		t.Fatalf("want a successful sync to clear the failure, got %v", got.SyncFailedAt)
	}
}

// fixedEODFetcher returns one closing price for each of the last few days, then the
// error, if any, that ends the stream.
type fixedEODFetcher struct{ err error }

func (f fixedEODFetcher) GetEOD(_ context.Context, symbols []string, _, _ *time.Time) iter.Seq2[marketdata.EOD, error] {
	return func(yield func(marketdata.EOD, error) bool) {
		today := date.StartOfDayUTC(time.Now())
		for d := 5; d >= 2; d-- {
			if !yield(marketdata.EOD{ID: uuid.New(), Symbol: symbols[0], Date: today.AddDate(0, 0, -d), Open: 8_000, Close: 8_100}, nil) {
				return
			}
		}
		if f.err != nil {
			yield(marketdata.EOD{}, f.err)
		}
	}
}

// TestPortfolioRebuildLeavesListingsUnlocked runs a rebuild through the real market-data
// sync on a real database. The rebuild used to sync inside its own transaction and
// commit the listing as syncing for good.
func TestPortfolioRebuildLeavesListingsUnlocked(t *testing.T) {
	cases := map[string]error{
		"sync succeeds": nil,
		"sync fails":    errors.New("rate limit reached"),
	}
	for name, fetchErr := range cases {
		t.Run(name, func(t *testing.T) {
			db := newTestDB(t)
			ctx := context.Background()
			store := storage.NewSQLXPortfolioStore(db)
			mdStore := storage.NewSQLXMarketDataStore(db)
			accountID := seedPortfolioAccount(t, db)

			isin := "NL0009272749"
			listing := createSyncableListing(t, mdStore, isin)
			tx, err := portfolio.NewManualTransaction(portfolio.TransactionData{
				Source: "DEGIRO", OccurredAt: time.Now().AddDate(0, 0, -10), ISIN: &isin, Type: portfolio.TxBuy, Quantity: 10, Price: 80, Amount: 800,
			}, accountID)
			if err != nil {
				t.Fatalf("new transaction: %v", err)
			}
			if err := store.CreateTransaction(ctx, tx); err != nil {
				t.Fatalf("create transaction: %v", err)
			}

			syncer := marketdata.NewSyncer(mdStore, map[marketdata.Source]marketdata.EODFetcher{
				marketdata.SourceMarketStack: fixedEODFetcher{err: fetchErr},
			})
			builder := portfolio.NewBuilder(
				marketdata.NewQueries(mdStore, syncer), marketdata.NewCommands(mdStore, syncer),
				store, store, store, store, nil, nil,
			)
			if err := builder.Build(ctx, accountID); err != nil {
				t.Fatalf("rebuild: %v", err)
			}

			got := reloadListing(t, mdStore, listing.ID)
			if got.Syncing {
				t.Fatal("want the listing unlocked after the rebuild")
			}
			if fetchErr == nil && (got.AccumulatedEnd == nil || got.SyncFailedAt != nil) {
				t.Fatalf("want the sync recorded, accumulated end %v, failed at %v", got.AccumulatedEnd, got.SyncFailedAt)
			}
			if fetchErr != nil && (got.AccumulatedEnd != nil || got.SyncFailedAt == nil) {
				t.Fatalf("want the failure recorded and the range kept, accumulated end %v, failed at %v", got.AccumulatedEnd, got.SyncFailedAt)
			}
		})
	}
}
