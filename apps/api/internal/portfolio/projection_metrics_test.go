package portfolio

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lennardclaproth/ta11y/internal/money"
	"github.com/lennardclaproth/ta11y/internal/sorting"
)

func euros(v float64) money.Price { return money.Price(int64(v * float64(money.Scale))) }

func march(d int) time.Time { return time.Date(2026, 3, d, 0, 0, 0, 0, time.UTC) }

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestSummarizePortfolioMeasuresChangesFromTheBaseline(t *testing.T) {
	baseline := &PortfolioSnapshot{OccurredAt: march(1), MarketValue: euros(1000), TotalPnL: euros(100), Income: euros(5), Fees: euros(1), Taxes: euros(1)}
	snapshots := []*PortfolioSnapshot{
		{OccurredAt: march(2), MarketValue: euros(1100), CostBasis: euros(900), TotalPnL: euros(200), Income: euros(5), Fees: euros(1), Taxes: euros(1), TimeWeightedReturnPct: 10},
		{OccurredAt: march(3), MarketValue: euros(1600), CostBasis: euros(1400), TotalPnL: euros(190), Income: euros(15), Fees: euros(3), Taxes: euros(2), TimeWeightedReturnPct: -10},
	}

	got := SummarizePortfolio(baseline, snapshots)
	if got == nil {
		t.Fatal("SummarizePortfolio = nil, want a period")
	}
	if !got.From.Equal(march(2)) || !got.To.Equal(march(3)) {
		t.Fatalf("period = %s..%s, want the snapshot days", got.From, got.To)
	}
	if got.MarketValue != euros(1600) || got.CostBasis != euros(1400) || got.TotalPnL != euros(190) {
		t.Fatalf("end figures = %v/%v/%v, want the last snapshot's", got.MarketValue, got.CostBasis, got.TotalPnL)
	}
	if got.PaidIn != euros(1410) {
		t.Fatalf("PaidIn = %v, want value less profit (1410)", got.PaidIn)
	}
	if got.PaidInChange != euros(510) {
		t.Fatalf("PaidInChange = %v, want 510 (1410 - 900)", got.PaidInChange)
	}
	if got.PeriodPnL != euros(90) || got.Dividends != euros(10) || got.Costs != euros(3) {
		t.Fatalf("changes = pnl %v, dividends %v, costs %v; want 90, 10, 3", got.PeriodPnL, got.Dividends, got.Costs)
	}
	if !near(got.TimeWeightedReturnPct, -1) {
		t.Fatalf("TimeWeightedReturnPct = %v, want -1 (1.1 * 0.9 - 1)", got.TimeWeightedReturnPct)
	}
}

func TestSummarizePortfolioWithoutSnapshotsIsNil(t *testing.T) {
	if got := SummarizePortfolio(nil, nil); got != nil {
		t.Fatalf("SummarizePortfolio = %+v, want nil", got)
	}
}

func TestSummarizePositionDoesNotCountABuyAsReturn(t *testing.T) {
	baseline := &PositionSnapshot{OccurredAt: march(1), MarketValue: euros(100), CostBasis: euros(100)}
	snapshots := []*PositionSnapshot{
		// Price up 10%.
		{OccurredAt: march(2), MarketValue: euros(110), CostBasis: euros(100), TotalPnL: euros(10)},
		// Bought 110 more at the same price: value doubles, result does not move.
		{OccurredAt: march(3), MarketValue: euros(220), CostBasis: euros(210), TotalPnL: euros(10), Quantity: 2},
	}

	got := SummarizePosition(baseline, snapshots)
	if got == nil {
		t.Fatal("SummarizePosition = nil, want a period")
	}
	if !near(got.TimeWeightedReturnPct, 10) {
		t.Fatalf("TimeWeightedReturnPct = %v, want 10", got.TimeWeightedReturnPct)
	}
	if got.PeriodPnL != euros(10) || got.StartValue != euros(100) || got.MarketValue != euros(220) || got.Quantity != 2 {
		t.Fatalf("got %+v", got)
	}
}

func TestDevelopmentSeriesChainsTheReturn(t *testing.T) {
	points := DevelopmentSeries(&PortfolioSnapshot{}, []*PortfolioSnapshot{
		{OccurredAt: march(1), MarketValue: euros(100), TotalPnL: euros(0)},
		{OccurredAt: march(2), MarketValue: euros(110), TotalPnL: euros(10), TimeWeightedReturnPct: 10},
		{OccurredAt: march(3), MarketValue: euros(121), TotalPnL: euros(21), TimeWeightedReturnPct: 10},
	})
	if len(points) != 3 {
		t.Fatalf("len = %d, want 3", len(points))
	}
	if !near(points[0].TimeWeightedReturnPct, 0) || !near(points[2].TimeWeightedReturnPct, 21) {
		t.Fatalf("returns = %v, %v; want 0 and 21", points[0].TimeWeightedReturnPct, points[2].TimeWeightedReturnPct)
	}
	if points[2].PaidIn != euros(100) {
		t.Fatalf("PaidIn = %v, want 100", points[2].PaidIn)
	}
}

func TestFirstDayOfAPeriodStartingFromNothingCountsAgainstCostBasis(t *testing.T) {
	// Bought for 100, worth 110 at the first close, then flat.
	positions := []*PositionSnapshot{
		{OccurredAt: march(1), MarketValue: euros(110), CostBasis: euros(100), TotalPnL: euros(10)},
		{OccurredAt: march(2), MarketValue: euros(110), CostBasis: euros(100), TotalPnL: euros(10)},
	}
	position := SummarizePosition(nil, positions)
	if position.PeriodPnL != euros(10) || !near(position.TimeWeightedReturnPct, 10) {
		t.Fatalf("position pnl %v, return %v; want 10 and 10%%", position.PeriodPnL, position.TimeWeightedReturnPct)
	}

	snapshots := []*PortfolioSnapshot{
		{OccurredAt: march(1), MarketValue: euros(110), CostBasis: euros(100), TotalPnL: euros(10)},
		{OccurredAt: march(2), MarketValue: euros(110), CostBasis: euros(100), TotalPnL: euros(10)},
	}
	if got := SummarizePortfolio(nil, snapshots); !near(got.TimeWeightedReturnPct, 10) {
		t.Fatalf("portfolio return = %v, want 10", got.TimeWeightedReturnPct)
	}
	if got := DevelopmentSeries(nil, snapshots); !near(got[0].TimeWeightedReturnPct, 10) {
		t.Fatalf("development first point = %v, want 10", got[0].TimeWeightedReturnPct)
	}
	// With a baseline the stored daily return is used as it is.
	if got := SummarizePortfolio(&PortfolioSnapshot{}, snapshots); !near(got.TimeWeightedReturnPct, 0) {
		t.Fatalf("portfolio return after a baseline = %v, want 0", got.TimeWeightedReturnPct)
	}
}

func TestSignedAmountMakesAWithdrawalNegative(t *testing.T) {
	withdrawal := Transaction{Type: TxCash, Quantity: -1, AmountCents: euros(250)}
	if got := SignedAmount(withdrawal); got != -euros(250) {
		t.Fatalf("withdrawal = %v, want -250", got)
	}
	deposit := Transaction{Type: TxCash, Quantity: 1, AmountCents: euros(250)}
	dividend := Transaction{Type: TxDividend, Quantity: -1, AmountCents: euros(4)}
	if SignedAmount(deposit) != euros(250) || SignedAmount(dividend) != euros(4) {
		t.Fatal("only a cash withdrawal is negative")
	}
}

func TestPositionWeightsSkipClosedAndUnpricedPositions(t *testing.T) {
	value := func(v float64) *int64 { scaled := int64(euros(v)); return &scaled }
	open1 := &PositionWithLatestSnapshot{ID: uuid.New(), MarketValue: value(300)}
	open2 := &PositionWithLatestSnapshot{ID: uuid.New(), MarketValue: value(100)}
	closed := &PositionWithLatestSnapshot{ID: uuid.New(), MarketValue: value(500), IsClosed: true}
	unlinked := &PositionWithLatestSnapshot{ID: uuid.New(), CostBasis: euros(50)}

	weights := PositionWeightsPct([]*PositionWithLatestSnapshot{open1, open2, closed, unlinked})
	if !near(weights[open1.ID], 75) || !near(weights[open2.ID], 25) {
		t.Fatalf("weights = %v, want 75 and 25", weights)
	}
	if _, ok := weights[closed.ID]; ok {
		t.Fatal("a closed position must carry no weight")
	}
	if _, ok := weights[unlinked.ID]; ok {
		t.Fatal("an unlinked position must carry no weight")
	}
}

// positionStore serves fixed positions and counts snapshot reads.
type positionStore struct {
	positions     []*PositionWithLatestSnapshot
	snapshotReads int
}

func (s *positionStore) SnapshotsForAccount(context.Context, uuid.UUID, *int, *int, *time.Time, *time.Time, *sorting.Direction) ([]*PortfolioSnapshot, error) {
	return nil, nil
}

func (s *positionStore) PositionsWithLatestSnapshot(_ context.Context, _ uuid.UUID, includeClosed bool) ([]*PositionWithLatestSnapshot, error) {
	var out []*PositionWithLatestSnapshot
	for _, position := range s.positions {
		if includeClosed || !position.IsClosed {
			out = append(out, position)
		}
	}
	return out, nil
}

func (s *positionStore) PositionWithLatestSnapshot(_ context.Context, _ uuid.UUID, positionID uuid.UUID) (*PositionWithLatestSnapshot, error) {
	for _, position := range s.positions {
		if position.ID == positionID {
			return position, nil
		}
	}
	return nil, nil
}

func (s *positionStore) ImportedProducts(context.Context, uuid.UUID, uuid.UUID) ([]ImportedProduct, error) {
	return nil, nil
}

func (s *positionStore) PositionSnapshots(context.Context, uuid.UUID, uuid.UUID, *int, *time.Time, *time.Time, *sorting.Direction) ([]*PositionSnapshot, error) {
	s.snapshotReads++
	return nil, nil
}

func (s *positionStore) FetchForAccount(context.Context, TransactionListQuery) (*TransactionListResult, error) {
	return nil, nil
}

func TestPositionReturnOfAnUnknownPositionIsNotFound(t *testing.T) {
	queries := NewQueries(&positionStore{}, nil)
	if _, err := queries.PositionReturn(context.Background(), uuid.New(), uuid.New(), nil, nil); !errors.Is(err, ErrPositionNotFound) {
		t.Fatalf("err = %v, want ErrPositionNotFound", err)
	}
}

func TestPositionReturnOfAnUnlinkedPositionHasNoPeriod(t *testing.T) {
	unlinked := &PositionWithLatestSnapshot{ID: uuid.New(), CostBasis: euros(250)}
	store := &positionStore{positions: []*PositionWithLatestSnapshot{unlinked}}

	got, err := NewQueries(store, nil).PositionReturn(context.Background(), uuid.New(), unlinked.ID, nil, nil)
	if err != nil {
		t.Fatalf("PositionReturn: %v", err)
	}
	if got.Position != unlinked || got.Period != nil {
		t.Fatalf("got %+v, want the position without a period", got)
	}
	if store.snapshotReads != 0 {
		t.Fatal("an unlinked position has no snapshots to read")
	}
}

func TestOverviewCountsUnlinkedAndUnpricedPositions(t *testing.T) {
	listing := uuid.New()
	value := int64(euros(1100))
	store := &positionStore{positions: []*PositionWithLatestSnapshot{
		{ID: uuid.New(), ListingID: &listing, CostBasis: euros(1000), MarketValue: &value},
		{ID: uuid.New(), ListingID: &listing, CostBasis: euros(70)},
		{ID: uuid.New(), CostBasis: euros(250)},
		{ID: uuid.New(), CostBasis: euros(50)},
		{ID: uuid.New(), CostBasis: euros(999), IsClosed: true},
	}}

	got, err := NewQueries(store, nil).Overview(context.Background(), uuid.New(), nil, nil)
	if err != nil {
		t.Fatalf("Overview: %v", err)
	}
	if got.UnlinkedPositions != 2 || got.UnlinkedCostBasis != euros(300) {
		t.Fatalf("unlinked = %d / %v, want 2 / 300", got.UnlinkedPositions, got.UnlinkedCostBasis)
	}
	if got.UnpricedPositions != 1 || got.UnpricedCostBasis != euros(70) {
		t.Fatalf("unpriced = %d / %v, want 1 / 70", got.UnpricedPositions, got.UnpricedCostBasis)
	}
	if got.Period != nil {
		t.Fatal("no snapshots must give no period")
	}
}
