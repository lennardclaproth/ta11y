//go:build integration

package integration

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lennardclaproth/ta11y/internal/date"
	"github.com/lennardclaproth/ta11y/internal/marketdata"
	"github.com/lennardclaproth/ta11y/internal/money"
	"github.com/lennardclaproth/ta11y/internal/portfolio"
	"github.com/lennardclaproth/ta11y/internal/sorting"
	"github.com/lennardclaproth/ta11y/internal/storage"
)

func euro(v int64) money.Price { return money.Price(v * money.Scale) }

// portfolioReadFixture is one account holding a priced, an unpriced and an unlinked
// position, with three days of snapshots for the priced one.
type portfolioReadFixture struct {
	store     *storage.SQLXPortfolioStore
	queries   *portfolio.Queries
	accountID uuid.UUID
	priced    *portfolio.Position
	unpriced  *portfolio.Position
	unlinked  *portfolio.Position
	days      []time.Time
}

func seedPortfolioRead(t *testing.T) portfolioReadFixture {
	t.Helper()
	db := newTestDB(t)
	ctx := context.Background()
	store := storage.NewSQLXPortfolioStore(db)
	marketData := storage.NewSQLXMarketDataStore(db)
	accountID := seedPortfolioAccount(t, db)

	isin, kind, exchange, currency := "IE00B4L5Y983", "ETF", "XAMS", money.CurrencyEUR
	listing := &marketdata.Listing{
		ID: uuid.New(), Symbol: "IWDA.AS", Name: "World ETF", Source: marketdata.SourceMarketStack,
		ISIN: &isin, Type: &kind, Exchange: &exchange, Currency: &currency,
	}
	if err := marketData.Create(ctx, listing); err != nil {
		t.Fatalf("create listing: %v", err)
	}
	bare := newListing(t, marketData, ctx, "NOPRICE.AS")

	days := []time.Time{
		time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 3, 3, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC),
	}
	symbol, ownISIN := "NOPRICE.AS", "XS0000000001"
	priced := &portfolio.Position{
		ID: uuid.New(), AccountID: accountID, ISIN: &isin, ListingID: &listing.ID, OpenDate: days[0],
		Quantity: 2, CostBasis: euro(200), Income: euro(3), Fees: euro(1),
	}
	unpriced := &portfolio.Position{
		ID: uuid.New(), AccountID: accountID, Symbol: &symbol, ListingID: &bare.ID, OpenDate: days[0],
		Quantity: 1, CostBasis: euro(50),
	}
	unlinked := &portfolio.Position{
		ID: uuid.New(), AccountID: accountID, ISIN: &ownISIN, OpenDate: days[0],
		Quantity: 5, CostBasis: euro(250),
	}
	if err := store.CreateMany(ctx, []*portfolio.Position{priced, unpriced, unlinked}); err != nil {
		t.Fatalf("create positions: %v", err)
	}

	var positionSnapshots []*portfolio.PositionSnapshot
	var portfolioSnapshots []*portfolio.PortfolioSnapshot
	var previous *portfolio.PositionSnapshot
	var previousPortfolio *portfolio.PortfolioSnapshot
	for i, day := range days {
		snapshot, err := portfolio.NewPositionSnapshot(priced.ID, accountID, listing.ID, listing.Symbol, listing.Name,
			2, euro(100+int64(i)*5), euro(200), 0, 0, 0, 0, day, previous)
		if err != nil {
			t.Fatalf("new position snapshot: %v", err)
		}
		positionSnapshots = append(positionSnapshots, snapshot)
		previous = snapshot
		previousPortfolio = portfolio.NewPortfolioSnapshot(accountID, day, 0, []*portfolio.PositionSnapshot{snapshot}, previousPortfolio)
		portfolioSnapshots = append(portfolioSnapshots, previousPortfolio)
	}
	if err := store.CreatePositionSnapshots(ctx, positionSnapshots); err != nil {
		t.Fatalf("create position snapshots: %v", err)
	}
	if err := store.CreatePortfolioSnapshots(ctx, portfolioSnapshots); err != nil {
		t.Fatalf("create portfolio snapshots: %v", err)
	}

	return portfolioReadFixture{
		store:     store,
		queries:   portfolio.NewQueries(store, marketdata.NewQueries(marketData, nil)),
		accountID: accountID,
		priced:    priced,
		unpriced:  unpriced,
		unlinked:  unlinked,
		days:      days,
	}
}

func TestPositionsWithLatestSnapshotCarryListingAndPriceState(t *testing.T) {
	f := seedPortfolioRead(t)
	ctx := context.Background()

	rows, err := f.store.PositionsWithLatestSnapshot(ctx, f.accountID, false)
	if err != nil {
		t.Fatalf("positions: %v", err)
	}
	byID := map[uuid.UUID]*portfolio.PositionWithLatestSnapshot{}
	for _, row := range rows {
		byID[row.ID] = row
	}
	if len(byID) != 3 {
		t.Fatalf("got %d positions, want 3", len(byID))
	}

	priced := byID[f.priced.ID]
	if priced.Unlinked() || priced.Unpriced() {
		t.Fatal("the priced position must be neither unlinked nor unpriced")
	}
	if priced.MarketValue == nil || *priced.MarketValue != int64(euro(220)) || priced.TotalPnL == nil || *priced.TotalPnL != int64(euro(20)) {
		t.Fatalf("priced value/pnl = %v/%v, want the last snapshot's 220/20", priced.MarketValue, priced.TotalPnL)
	}
	if priced.ListingISIN == nil || *priced.ListingISIN != "IE00B4L5Y983" || priced.ListingType == nil || *priced.ListingType != "ETF" ||
		priced.Exchange == nil || *priced.Exchange != "XAMS" || priced.Currency == nil || *priced.Currency != money.CurrencyEUR {
		t.Fatalf("listing details = %v %v %v %v", priced.ListingISIN, priced.ListingType, priced.Exchange, priced.Currency)
	}
	if priced.Income != euro(3) || priced.Fees != euro(1) {
		t.Fatalf("income/fees = %v/%v, want 3/1", priced.Income, priced.Fees)
	}

	unpriced := byID[f.unpriced.ID]
	if !unpriced.Unpriced() || unpriced.Unlinked() || unpriced.MarketValue != nil || unpriced.Currency != nil || unpriced.ListingISIN != nil {
		t.Fatalf("unpriced = %+v, want linked without snapshot and NULL listing details", unpriced)
	}

	unlinked := byID[f.unlinked.ID]
	if !unlinked.Unlinked() || unlinked.MarketValue != nil || unlinked.ListingType != nil || unlinked.CostBasis != euro(250) {
		t.Fatalf("unlinked = %+v, want no listing, no value and its cost basis", unlinked)
	}
	if unlinked.ISIN == nil || *unlinked.ISIN != "XS0000000001" {
		t.Fatalf("unlinked ISIN = %v, want its own", unlinked.ISIN)
	}

	one, err := f.store.PositionWithLatestSnapshot(ctx, f.accountID, f.unlinked.ID)
	if err != nil || one == nil || one.ID != f.unlinked.ID {
		t.Fatalf("position by id = %v, %v", one, err)
	}
	if missing, err := f.store.PositionWithLatestSnapshot(ctx, f.accountID, uuid.New()); err != nil || missing != nil {
		t.Fatalf("unknown position = %v, %v; want nil", missing, err)
	}
	if foreign, err := f.store.PositionWithLatestSnapshot(ctx, uuid.New(), f.priced.ID); err != nil || foreign != nil {
		t.Fatalf("another account's position = %v, %v; want nil", foreign, err)
	}
}

func TestPositionSnapshotsFilterByPositionAndRange(t *testing.T) {
	f := seedPortfolioRead(t)
	end := date.EndOfDayUTC(f.days[2])
	asc := sorting.ASC

	snapshots, err := f.store.PositionSnapshots(context.Background(), f.accountID, f.priced.ID, nil, &f.days[1], &end, &asc)
	if err != nil {
		t.Fatalf("position snapshots: %v", err)
	}
	if len(snapshots) != 2 || !snapshots[0].OccurredAt.Equal(f.days[1]) || !snapshots[1].OccurredAt.Equal(f.days[2]) {
		t.Fatalf("got %d snapshots, want days 2 and 3 ascending", len(snapshots))
	}
	if none, err := f.store.PositionSnapshots(context.Background(), f.accountID, f.unlinked.ID, nil, nil, nil, nil); err != nil || len(none) != 0 {
		t.Fatalf("unlinked snapshots = %d, %v; want none", len(none), err)
	}
}

func TestPortfolioQueriesOverPeriods(t *testing.T) {
	f := seedPortfolioRead(t)
	ctx := context.Background()
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

	points, err := f.queries.Development(ctx, f.accountID, &f.days[1], &f.days[2])
	if err != nil {
		t.Fatalf("development: %v", err)
	}
	if len(points) != 2 || points[1].MarketValue != euro(220) || points[1].PaidIn != euro(200) {
		t.Fatalf("development = %+v", points)
	}
	if !near(points[1].TimeWeightedReturnPct, 10) {
		t.Fatalf("development return = %v, want 10 (from the day-1 value of 200)", points[1].TimeWeightedReturnPct)
	}

	overview, err := f.queries.Overview(ctx, f.accountID, nil, nil)
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if overview.UnlinkedPositions != 1 || overview.UnlinkedCostBasis != euro(250) || overview.UnpricedPositions != 1 || overview.UnpricedCostBasis != euro(50) {
		t.Fatalf("overview left-out positions = %+v", overview)
	}
	if overview.Period == nil || overview.Period.MarketValue != euro(220) || !near(overview.Period.TimeWeightedReturnPct, 10) {
		t.Fatalf("overview period = %+v", overview.Period)
	}

	result, err := f.queries.PositionReturn(ctx, f.accountID, f.priced.ID, &f.days[1], nil)
	if err != nil || result.Period == nil {
		t.Fatalf("position return = %+v, %v", result, err)
	}
	if result.Period.PeriodPnL != euro(20) || result.Period.StartValue != euro(200) || !near(result.Period.TimeWeightedReturnPct, 10) {
		t.Fatalf("position period = %+v", result.Period)
	}
}

func TestPortfolioTransactionSearchTakesWildcardsLiterally(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	store := storage.NewSQLXPortfolioStore(db)
	accountID := seedPortfolioAccount(t, db)

	tx, err := portfolio.NewManualTransaction(portfolio.TransactionData{
		Source:      "DEGIRO",
		OccurredAt:  time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC),
		Description: "Deposit",
		Type:        portfolio.TxCash,
		Amount:      100,
	}, accountID)
	if err != nil {
		t.Fatalf("new transaction: %v", err)
	}
	if err := store.CreateTransaction(ctx, tx); err != nil {
		t.Fatalf("create transaction: %v", err)
	}

	for search, want := range map[string]int{"depo": 1, "%": 0, "_": 0} {
		result, err := store.FetchForAccount(ctx, portfolio.TransactionListQuery{AccountID: accountID, Q: search})
		if err != nil {
			t.Fatalf("search %q: %v", search, err)
		}
		if result.Total != want {
			t.Fatalf("search %q matched %d, want %d", search, result.Total, want)
		}
	}
}
