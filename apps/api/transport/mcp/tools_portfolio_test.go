package mcp

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lennardclaproth/ta11y/internal/money"
	"github.com/lennardclaproth/ta11y/internal/portfolio"
)

func TestPortfolioTransactionSearchIsScopedAndBounded(t *testing.T) {
	account := uuid.New()
	query, err := SearchPortfolioTransactionsInput{Type: "dividend", Origin: "import", Limit: 1000, Offset: -5, To: "2026-03-31"}.toQuery(account)
	if err != nil {
		t.Fatalf("toQuery: %v", err)
	}
	if query.AccountID != account {
		t.Fatalf("AccountID = %s, want the token's account", query.AccountID)
	}
	if query.Type == nil || *query.Type != portfolio.TxDividend {
		t.Fatal("type was not carried over")
	}
	if query.Origin == nil || *query.Origin != portfolio.TransactionOriginImport {
		t.Fatal("origin was not carried over")
	}
	if query.Limit != maxPageSize || query.Offset != 0 {
		t.Fatalf("limit/offset = %d/%d, want %d/0", query.Limit, query.Offset, maxPageSize)
	}
	if query.To == nil || query.To.Hour() != 23 {
		t.Fatalf("To = %v, want the end of the last day", query.To)
	}
	if query.SortOrder != portfolio.TransactionSortOrderDesc {
		t.Fatalf("SortOrder = %s, want desc by default", query.SortOrder)
	}

	defaults, err := SearchPortfolioTransactionsInput{}.toQuery(account)
	if err != nil || defaults.Limit != defaultPageSize {
		t.Fatalf("default limit = %d, %v; want %d", defaults.Limit, err, defaultPageSize)
	}

	long := strings.Repeat("x", maxSearchTextLength+1)
	for _, bad := range []SearchPortfolioTransactionsInput{{Type: "SPLIT"}, {Origin: "robot"}, {SortOrder: "sideways"}, {From: "yesterday"}, {Query: long}, {Source: long}, {Listing: long}} {
		if _, err := bad.toQuery(account); err == nil {
			t.Fatalf("%+v must be refused", bad)
		}
	}

	// The limit counts characters, not bytes: 200 two-byte characters are accepted.
	accented := strings.Repeat("é", maxSearchTextLength)
	if _, err := (SearchPortfolioTransactionsInput{Query: accented}).toQuery(account); err != nil {
		t.Fatalf("%d accented characters must be accepted: %v", maxSearchTextLength, err)
	}
}

func TestUnlinkedPositionShowsItsCostBasisWithoutAValue(t *testing.T) {
	isin := "NL0000000001"
	position := &portfolio.PositionWithLatestSnapshot{
		ID:        uuid.New(),
		ISIN:      &isin,
		CostBasis: money.Price(250 * money.Scale),
		OpenDate:  time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC),
	}

	got := toPosition(position, portfolio.PositionWeightsPct([]*portfolio.PositionWithLatestSnapshot{position}))
	if !got.Unlinked {
		t.Fatal("a position without a listing must be flagged unlinked")
	}
	if got.CostBasis != "250.00" {
		t.Fatalf("CostBasis = %q, want 250.00", got.CostBasis)
	}
	if got.MarketValue != nil || got.WeightPct != nil || got.TotalPnL != nil {
		t.Fatalf("got value %v, weight %v, pnl %v; want none for an unlinked position", got.MarketValue, got.WeightPct, got.TotalPnL)
	}
	if got.ISIN == nil || *got.ISIN != isin {
		t.Fatal("an unlinked position must keep its own ISIN")
	}
}

func TestLinkedPositionCarriesListingDetails(t *testing.T) {
	listing := uuid.New()
	value := 400 * money.Scale
	isin, kind, exchange, currency := "US0000000002", "ETF", "XAMS", money.CurrencyEUR
	position := &portfolio.PositionWithLatestSnapshot{
		ID:          uuid.New(),
		ListingID:   &listing,
		CostBasis:   money.Price(300 * money.Scale),
		MarketValue: &value,
		ListingISIN: &isin,
		ListingType: &kind,
		Exchange:    &exchange,
		Currency:    &currency,
		Income:      money.Price(5 * money.Scale),
		Fees:        money.Price(1 * money.Scale),
		Taxes:       money.Price(1 * money.Scale),
	}

	got := toPosition(position, portfolio.PositionWeightsPct([]*portfolio.PositionWithLatestSnapshot{position}))
	if got.Unlinked {
		t.Fatal("a linked position must not be flagged unlinked")
	}
	if got.MarketValue == nil || *got.MarketValue != "400.00" {
		t.Fatalf("MarketValue = %v, want 400.00", got.MarketValue)
	}
	if got.WeightPct == nil || *got.WeightPct != 100 {
		t.Fatalf("WeightPct = %v, want 100", got.WeightPct)
	}
	if *got.ISIN != isin || *got.Type != kind || *got.Exchange != exchange || *got.Currency != "EUR" {
		t.Fatalf("listing details = %v %v %v %v", *got.ISIN, *got.Type, *got.Exchange, *got.Currency)
	}
	if got.Dividends != "5.00" || got.Costs != "2.00" {
		t.Fatalf("dividends/costs = %s/%s, want 5.00/2.00", got.Dividends, got.Costs)
	}
}

func TestDevelopmentPointsKeepTheLastDayOfEachInterval(t *testing.T) {
	var points []portfolio.DevelopmentPoint
	for d := time.Date(2026, 1, 30, 0, 0, 0, 0, time.UTC); d.Before(time.Date(2026, 2, 3, 0, 0, 0, 0, time.UTC)); d = d.AddDate(0, 0, 1) {
		points = append(points, portfolio.DevelopmentPoint{Date: d, TimeWeightedReturnPct: float64(d.Day())})
	}

	monthly := toDevelopmentPoints(points, intervalMonth)
	if len(monthly) != 2 || monthly[0].Date != "2026-01-31" || monthly[1].Date != "2026-02-02" {
		t.Fatalf("monthly = %+v, want the last day of January and of February so far", monthly)
	}
	if daily := toDevelopmentPoints(points, intervalDay); len(daily) != len(points) {
		t.Fatalf("daily = %d points, want %d", len(daily), len(points))
	}
	if _, err := parseInterval("hourly"); err == nil {
		t.Fatal("an unknown interval must be refused")
	}
	if interval, err := parseInterval(""); err != nil || interval != intervalDay {
		t.Fatalf("default interval = %q, %v; want day", interval, err)
	}
}

func TestCashWithdrawalReadsNegative(t *testing.T) {
	withdrawal := portfolio.TransactionWithListingID{Transaction: portfolio.Transaction{
		ID:          uuid.New(),
		Type:        portfolio.TxCash,
		Quantity:    -1,
		AmountCents: money.Price(250 * money.Scale),
	}}
	if got := toPortfolioTransaction(withdrawal).Amount; got != "-250.00" {
		t.Fatalf("Amount = %q, want -250.00", got)
	}
	withdrawal.Quantity = 1
	if got := toPortfolioTransaction(withdrawal).Amount; got != "250.00" {
		t.Fatalf("deposit Amount = %q, want 250.00", got)
	}
}

func TestLinkedPositionWithoutPricesIsUnpriced(t *testing.T) {
	listing := uuid.New()
	position := &portfolio.PositionWithLatestSnapshot{ID: uuid.New(), ListingID: &listing, CostBasis: money.Price(70 * money.Scale)}

	got := toPosition(position, portfolio.PositionWeightsPct([]*portfolio.PositionWithLatestSnapshot{position}))
	if !got.Unpriced || got.Unlinked || got.MarketValue != nil || got.CostBasis != "70.00" {
		t.Fatalf("got %+v, want an unpriced position with only its cost basis", got)
	}
}
