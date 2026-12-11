package portfolio

import (
	"context"
	"errors"
	"iter"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lennardclaproth/ta11y/internal/marketdata"
	"github.com/lennardclaproth/ta11y/internal/money"
)

func positionSnap(positionID uuid.UUID, at time.Time, marketValue, costBasis, realized money.Price) *PositionSnapshot {
	return &PositionSnapshot{
		ID:          uuid.New(),
		PositionID:  positionID,
		OccurredAt:  at,
		MarketValue: marketValue,
		CostBasis:   costBasis,
		RealizedPnL: realized,
		TotalPnL:    realized,
	}
}

func TestAggregatePortfolioSnapshotsSumsPositionsGroupedPerPosition(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	// The builder hands snapshots over grouped per position, not per day.
	snaps := []*PositionSnapshot{
		positionSnap(a, day(2026, 1, 1), 100, 90, 0),
		positionSnap(a, day(2026, 1, 2), 110, 90, 0),
		positionSnap(a, day(2026, 1, 3), 120, 90, 0),
		positionSnap(b, day(2026, 1, 1), 1000, 900, 0),
		positionSnap(b, day(2026, 1, 2), 1100, 900, 0),
		positionSnap(b, day(2026, 1, 3), 1200, 900, 0),
	}

	got := aggregatePortfolioSnapshots(uuid.New(), snaps, day(2026, 1, 4))

	want := []money.Price{1100, 1210, 1320}
	if len(got) != len(want) {
		t.Fatalf("want %d daily snapshots, got %d", len(want), len(got))
	}
	for i, mv := range want {
		if got[i].MarketValue != mv {
			t.Errorf("day %d: want market value %d, got %d", i+1, mv, got[i].MarketValue)
		}
		if got[i].CostBasis != 990 {
			t.Errorf("day %d: want cost basis 990, got %d", i+1, got[i].CostBasis)
		}
	}
}

func TestAggregatePortfolioSnapshotsKeepsAClosedPositionsRealizedResult(t *testing.T) {
	closed, open := uuid.New(), uuid.New()
	snaps := []*PositionSnapshot{
		positionSnap(closed, day(2026, 1, 1), 100, 90, 0),
		positionSnap(closed, day(2026, 1, 2), 0, 0, 25),
		positionSnap(open, day(2026, 1, 1), 1000, 900, 0),
		positionSnap(open, day(2026, 1, 2), 1000, 900, 0),
		positionSnap(open, day(2026, 1, 3), 1000, 900, 0),
		positionSnap(open, day(2026, 1, 4), 1000, 900, 0),
	}

	got := aggregatePortfolioSnapshots(uuid.New(), snaps, day(2026, 1, 5))

	last := got[len(got)-1]
	if last.MarketValue != 1000 || last.CostBasis != 900 {
		t.Errorf("want market value 1000 and cost basis 900 after the close, got %d and %d", last.MarketValue, last.CostBasis)
	}
	if last.RealizedPnL != 25 {
		t.Errorf("want the closed position's realized 25 carried forward, got %d", last.RealizedPnL)
	}
	if last.NetCashflow != 0 {
		t.Errorf("want no cash flow on a quiet day after the close, got %d", last.NetCashflow)
	}
}

func TestAggregatePortfolioSnapshotsCarriesForwardAndStartsAtTheEarliestDay(t *testing.T) {
	late, early := uuid.New(), uuid.New()
	snaps := []*PositionSnapshot{
		positionSnap(late, day(2026, 1, 3), 50, 50, 0),
		positionSnap(early, day(2026, 1, 1), 200, 180, 0),
	}

	got := aggregatePortfolioSnapshots(uuid.New(), snaps, day(2026, 1, 5))

	if len(got) != 4 || !got[0].OccurredAt.Equal(day(2026, 1, 1)) {
		t.Fatalf("want 4 daily snapshots from 2026-01-01, got %d starting %v", len(got), got[0].OccurredAt)
	}
	want := []money.Price{200, 200, 250, 250}
	for i, mv := range want {
		if got[i].MarketValue != mv {
			t.Errorf("day %d: want market value %d, got %d", i+1, mv, got[i].MarketValue)
		}
	}
}

func TestLinkToListingGivesAnISINOnlyPositionTheListingSymbol(t *testing.T) {
	listing := &marketdata.Listing{ID: uuid.New(), Symbol: "TDT.AS"}
	pos := &Position{ISIN: ptrString("NL0009272749")}

	pos.linkToListing(listing)

	if pos.ListingID == nil || *pos.ListingID != listing.ID {
		t.Fatal("expected the position to be linked to the listing")
	}
	if pos.Symbol == nil || *pos.Symbol != "TDT.AS" {
		t.Fatalf("expected the listing symbol TDT.AS, got %v", pos.Symbol)
	}
}

func TestLinkToListingKeepsASymbolThePositionAlreadyHas(t *testing.T) {
	pos := &Position{Symbol: ptrString("NWIF")}

	pos.linkToListing(&marketdata.Listing{ID: uuid.New(), Symbol: "NWIF.AS"})

	if *pos.Symbol != "NWIF" {
		t.Fatalf("expected the entered symbol to stay, got %s", *pos.Symbol)
	}
}

type rebuildTxKey struct{}

func inRebuildTx(ctx context.Context) bool {
	in, _ := ctx.Value(rebuildTxKey{}).(bool)
	return in
}

// rebuildTrace records the order in which a rebuild opens its transaction and takes
// listing sync locks, and whether each lock was taken inside the transaction.
type rebuildTrace struct {
	events []string
}

// rebuildStore serves one account's transactions and accepts whatever the rebuild writes.
type rebuildStore struct {
	trace *rebuildTrace
	txs   []Transaction
}

func (s *rebuildStore) CreatePortfolioSnapshots(context.Context, []*PortfolioSnapshot) error {
	return nil
}
func (s *rebuildStore) Clean(context.Context, uuid.UUID) error { return nil }
func (s *rebuildStore) Do(ctx context.Context, fn func(txCtx context.Context) error) error {
	s.trace.events = append(s.trace.events, "tx")
	return fn(context.WithValue(ctx, rebuildTxKey{}, true))
}
func (s *rebuildStore) GetLastSnapshot(context.Context, uuid.UUID) (*PositionSnapshot, error) {
	return nil, nil
}
func (s *rebuildStore) CreatePositionSnapshots(context.Context, []*PositionSnapshot) error {
	return nil
}
func (s *rebuildStore) CreateMany(context.Context, []*Position) error        { return nil }
func (s *rebuildStore) UpdatePositions(context.Context, []Transaction) error { return nil }
func (s *rebuildStore) TransactionsForPosition(context.Context, uuid.UUID, *time.Time) ([]Transaction, error) {
	return s.txs, nil
}
func (s *rebuildStore) TransactionsForAccount(context.Context, uuid.UUID, string) ([]Transaction, error) {
	return s.txs, nil
}
func (s *rebuildStore) TryAcquireBuildLock(context.Context, uuid.UUID) (bool, error) {
	return true, nil
}
func (s *rebuildStore) ReleaseBuildLock(context.Context, uuid.UUID) error { return nil }

// listingStore serves one listing to marketdata.Queries. The embedded interface is nil:
// a call the rebuild should not make panics.
type listingStore struct {
	marketdata.QueryStore
	listing *marketdata.Listing
}

func (s *listingStore) Get(context.Context, uuid.UUID) (*marketdata.Listing, error) {
	return s.listing, nil
}
func (s *listingStore) GetByISIN(context.Context, string) (*marketdata.Listing, error) {
	return s.listing, nil
}
func (s *listingStore) GetEODForListing(context.Context, uuid.UUID, *time.Time, *time.Time, *int, *int, string) ([]*marketdata.EOD, error) {
	return nil, nil
}
func (s *listingStore) CountEODByListing(context.Context, uuid.UUID, *time.Time, *time.Time) (int, error) {
	return 0, nil
}
func (s *listingStore) SplitsForListing(context.Context, uuid.UUID) ([]marketdata.Split, error) {
	return nil, nil
}
func (s *listingStore) ShouldAccumulate(context.Context, uuid.UUID, bool) error { return nil }

// listingCommandStore serves the same listing to marketdata.Commands.
type listingCommandStore struct {
	marketdata.CommandStore
	ls *listingStore
}

func (s *listingCommandStore) Get(ctx context.Context, id uuid.UUID) (*marketdata.Listing, error) {
	return s.ls.Get(ctx, id)
}
func (s *listingCommandStore) ShouldAccumulate(ctx context.Context, id uuid.UUID, val bool) error {
	return s.ls.ShouldAccumulate(ctx, id, val)
}

type tracingSyncStore struct {
	trace   *rebuildTrace
	listing *marketdata.Listing
}

func (s *tracingSyncStore) Listing(context.Context, uuid.UUID) (*marketdata.Listing, error) {
	return s.listing, nil
}
func (s *tracingSyncStore) SetAccumulatedRange(context.Context, uuid.UUID, *time.Time, *time.Time) error {
	return nil
}
func (s *tracingSyncStore) MarkSyncFailed(context.Context, uuid.UUID, time.Time) error { return nil }
func (s *tracingSyncStore) TryAcquireSyncLock(ctx context.Context, _ uuid.UUID) (time.Time, bool, error) {
	if inRebuildTx(ctx) {
		s.trace.events = append(s.trace.events, "sync in tx")
	} else {
		s.trace.events = append(s.trace.events, "sync")
	}
	return time.Now(), true, nil
}
func (s *tracingSyncStore) ReleaseSyncLock(context.Context, uuid.UUID, time.Time) error { return nil }
func (s *tracingSyncStore) InsertEOD(context.Context, *marketdata.EOD) error            { return nil }

type erroringEODFetcher struct{ err error }

func (f erroringEODFetcher) GetEOD(context.Context, []string, *time.Time, *time.Time) iter.Seq2[marketdata.EOD, error] {
	return func(yield func(marketdata.EOD, error) bool) {
		if f.err != nil {
			yield(marketdata.EOD{}, f.err)
		}
	}
}

type warnLog struct{ warnings [][]any }

func (l *warnLog) Debug(context.Context, string, ...any)        {}
func (l *warnLog) Info(context.Context, string, ...any)         {}
func (l *warnLog) Error(context.Context, string, error, ...any) {}
func (l *warnLog) Warn(_ context.Context, _ string, fields ...any) {
	l.warnings = append(l.warnings, fields)
}

// newTracedBuilder wires a Builder over one stale listing and one buy of it, using the
// real marketdata Queries, Commands and Syncer so the sync path is the production one.
func newTracedBuilder(fetchErr error) (*Builder, *rebuildTrace, *marketdata.Listing, *warnLog) {
	trace := &rebuildTrace{}
	isin := "NL0009272749"
	listing := &marketdata.Listing{
		ID: uuid.New(), Symbol: "TDT.AS", ISIN: &isin, Active: true, Source: marketdata.SourceMarketStack,
	}
	ls := &listingStore{listing: listing}
	syncer := marketdata.NewSyncer(
		&tracingSyncStore{trace: trace, listing: listing},
		map[marketdata.Source]marketdata.EODFetcher{marketdata.SourceMarketStack: erroringEODFetcher{err: fetchErr}},
	)
	store := &rebuildStore{trace: trace, txs: []Transaction{{
		ID: uuid.New(), ISIN: &isin, Type: TxBuy, Quantity: 10, UnitPrice: 800, OccurredAt: time.Now().AddDate(0, 0, -5),
	}}}
	log := &warnLog{}
	builder := NewBuilder(
		marketdata.NewQueries(ls, syncer),
		marketdata.NewCommands(&listingCommandStore{ls: ls}, syncer),
		store, store, store, store, nil, log,
	)
	return builder, trace, listing, log
}

func TestBuildRefreshesPricesBeforeTheRebuildTransaction(t *testing.T) {
	builder, trace, _, _ := newTracedBuilder(nil)

	if err := builder.Build(context.Background(), uuid.New()); err != nil {
		t.Fatalf("Build: %v", err)
	}

	want := []string{"sync", "tx"}
	if len(trace.events) != len(want) || trace.events[0] != want[0] || trace.events[1] != want[1] {
		t.Fatalf("want the stale listing synced once, before the transaction opens %v, got %v", want, trace.events)
	}
}

func TestBuildRebuildsFromStoredPricesWhenTheRefreshFails(t *testing.T) {
	builder, trace, listing, log := newTracedBuilder(errors.New("provider rejected the api key"))

	if err := builder.Build(context.Background(), uuid.New()); err != nil {
		t.Fatalf("want a failed price refresh not to fail the rebuild, got %v", err)
	}

	for _, event := range trace.events {
		if event == "sync in tx" {
			t.Fatalf("want no sync inside the rebuild transaction, got %v", trace.events)
		}
	}
	if len(log.warnings) != 1 {
		t.Fatalf("want the failed refresh logged once, got %d warnings", len(log.warnings))
	}
	if !hasLogField(log.warnings[0], "listing_id", listing.ID) {
		t.Fatalf("want the warning to name listing %s, got %v", listing.ID, log.warnings[0])
	}
}

func hasLogField(fields []any, key string, value any) bool {
	for i := 0; i+1 < len(fields); i += 2 {
		if fields[i] == key && fields[i+1] == value {
			return true
		}
	}
	return false
}
