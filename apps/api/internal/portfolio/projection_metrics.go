package portfolio

import (
	"time"

	"github.com/google/uuid"
	"github.com/lennardclaproth/ta11y/internal/money"
)

// SnapshotReturnVsCostBasisPct computes total PnL percentage over cost basis.
func SnapshotReturnVsCostBasisPct(snapshot *PortfolioSnapshot) float64 {
	if snapshot == nil || snapshot.CostBasis == 0 {
		return 0
	}
	return (snapshot.TotalPnL.Float64() / snapshot.CostBasis.Float64()) * 100
}

// SnapshotValueIndex computes the index representation for a snapshot return.
func SnapshotValueIndex(snapshot *PortfolioSnapshot) float64 {
	if snapshot == nil {
		return 100
	}
	return 100.0 * (1 + (snapshot.TimeWeightedReturnPct / 100))
}

// SignedAmountForRead normalizes transaction amount sign for read-model responses.
func SignedAmountForRead(txType TransactionType, quantity, amount float64) float64 {
	if isWithdrawal(txType, quantity) {
		return -amount
	}
	return amount
}

// SignedAmount is a transaction's amount with the sign a reader expects: negative for a
// cash withdrawal, positive otherwise.
func SignedAmount(tx Transaction) money.Price {
	if isWithdrawal(tx.Type, tx.Quantity) {
		return -tx.AmountCents
	}
	return tx.AmountCents
}

// isWithdrawal reports whether a transaction takes cash out: a CASH row with a negative quantity.
func isWithdrawal(txType TransactionType, quantity float64) bool {
	return txType == TxCash && quantity < 0
}

// SnapshotPaidIn is the money put into the portfolio by a snapshot's day: its value less
// what that money earned.
func SnapshotPaidIn(snapshot *PortfolioSnapshot) money.Price {
	if snapshot == nil {
		return 0
	}
	return snapshot.MarketValue - snapshot.TotalPnL
}

// PortfolioPeriod is the portfolio at the end of a period and what changed within it.
type PortfolioPeriod struct {
	From time.Time // first snapshot day in the period
	To   time.Time // last snapshot day in the period

	MarketValue money.Price
	PaidIn      money.Price
	CostBasis   money.Price
	TotalPnL    money.Price
	TotalPnLPct float64

	PaidInChange money.Price
	PeriodPnL    money.Price
	Dividends    money.Price
	Costs        money.Price // fees and taxes
	// TimeWeightedReturnPct chains the daily time-weighted returns across the period,
	// so money put in or taken out does not count as return.
	TimeWeightedReturnPct float64
}

// SummarizePortfolio measures the ascending snapshots of a period against baseline, the
// last snapshot before it (nil when the period starts with the portfolio). It returns nil
// when there are no snapshots.
func SummarizePortfolio(baseline *PortfolioSnapshot, snapshots []*PortfolioSnapshot) *PortfolioPeriod {
	if len(snapshots) == 0 {
		return nil
	}
	start := baseline
	if start == nil {
		start = &PortfolioSnapshot{}
	}
	end := snapshots[len(snapshots)-1]
	growth := 1.0
	for i, snapshot := range snapshots {
		growth *= 1 + portfolioDailyReturnPct(baseline, i, snapshot)/100
	}
	return &PortfolioPeriod{
		From:                  snapshots[0].OccurredAt,
		To:                    end.OccurredAt,
		MarketValue:           end.MarketValue,
		PaidIn:                SnapshotPaidIn(end),
		CostBasis:             end.CostBasis,
		TotalPnL:              end.TotalPnL,
		TotalPnLPct:           SnapshotReturnVsCostBasisPct(end),
		PaidInChange:          SnapshotPaidIn(end) - SnapshotPaidIn(start),
		PeriodPnL:             end.TotalPnL - start.TotalPnL,
		Dividends:             end.Income - start.Income,
		Costs:                 (end.Fees + end.Taxes) - (start.Fees + start.Taxes),
		TimeWeightedReturnPct: (growth - 1) * 100,
	}
}

// portfolioDailyReturnPct is snapshot i's time-weighted return against the day before.
// A snapshot stores that against the previous snapshot; the very first one has none, so
// with no baseline its first day is measured against the cost basis it started with.
func portfolioDailyReturnPct(baseline *PortfolioSnapshot, i int, snapshot *PortfolioSnapshot) float64 {
	if i == 0 && baseline == nil {
		if snapshot.CostBasis <= 0 {
			return 0
		}
		return snapshot.TotalPnL.Float64() / snapshot.CostBasis.Float64() * 100
	}
	return snapshot.TimeWeightedReturnPct
}

// DevelopmentPoint is one day of the portfolio series.
type DevelopmentPoint struct {
	Date        time.Time
	MarketValue money.Price
	PaidIn      money.Price
	TotalPnL    money.Price
	// TimeWeightedReturnPct is the return chained from the start of the series.
	TimeWeightedReturnPct float64
}

// DevelopmentSeries turns ascending snapshots into a series whose time-weighted return
// is chained from baseline, the last snapshot before them (nil when the series starts
// with the portfolio).
func DevelopmentSeries(baseline *PortfolioSnapshot, snapshots []*PortfolioSnapshot) []DevelopmentPoint {
	points := make([]DevelopmentPoint, 0, len(snapshots))
	growth := 1.0
	for i, snapshot := range snapshots {
		growth *= 1 + portfolioDailyReturnPct(baseline, i, snapshot)/100
		points = append(points, DevelopmentPoint{
			Date:                  snapshot.OccurredAt,
			MarketValue:           snapshot.MarketValue,
			PaidIn:                SnapshotPaidIn(snapshot),
			TotalPnL:              snapshot.TotalPnL,
			TimeWeightedReturnPct: (growth - 1) * 100,
		})
	}
	return points
}

// PositionPeriod is one position at the end of a period and what changed within it.
type PositionPeriod struct {
	From time.Time // first snapshot day in the period
	To   time.Time // last snapshot day in the period

	Quantity    float64
	StartValue  money.Price
	MarketValue money.Price
	CostBasis   money.Price
	TotalPnL    money.Price
	TotalPnLPct float64

	PeriodPnL money.Price
	Dividends money.Price
	Costs     money.Price // fees and taxes
	// TimeWeightedReturnPct chains each day's change in result over the previous day's
	// value (over the cost basis on a day that starts from nothing), so buying or selling
	// does not count as return.
	TimeWeightedReturnPct float64
}

// SummarizePosition measures a position's ascending snapshots of a period against
// baseline, its last snapshot before the period (nil when it opened within it). It
// returns nil when there are no snapshots.
func SummarizePosition(baseline *PositionSnapshot, snapshots []*PositionSnapshot) *PositionPeriod {
	if len(snapshots) == 0 {
		return nil
	}
	start := baseline
	if start == nil {
		start = &PositionSnapshot{}
	}
	end := snapshots[len(snapshots)-1]
	growth := 1.0
	previous := baseline
	for _, snapshot := range snapshots {
		var previousPnL money.Price
		if previous != nil {
			previousPnL = previous.TotalPnL
		}
		// A day that starts with nothing held measures against what was paid in that day.
		base := snapshot.CostBasis
		if previous != nil && previous.MarketValue > 0 {
			base = previous.MarketValue
		}
		if base > 0 {
			growth *= 1 + (snapshot.TotalPnL-previousPnL).Float64()/base.Float64()
		}
		previous = snapshot
	}
	return &PositionPeriod{
		From:                  snapshots[0].OccurredAt,
		To:                    end.OccurredAt,
		Quantity:              end.Quantity,
		StartValue:            start.MarketValue,
		MarketValue:           end.MarketValue,
		CostBasis:             end.CostBasis,
		TotalPnL:              end.TotalPnL,
		TotalPnLPct:           end.TotalPnLPct,
		PeriodPnL:             end.TotalPnL - start.TotalPnL,
		Dividends:             end.Income - start.Income,
		Costs:                 (end.Fees + end.Taxes) - (start.Fees + start.Taxes),
		TimeWeightedReturnPct: (growth - 1) * 100,
	}
}

// PositionWeightsPct returns each open, priced position's share of the open positions'
// market value, in percent. Closed and unpriced positions carry no weight.
func PositionWeightsPct(positions []*PositionWithLatestSnapshot) map[uuid.UUID]float64 {
	var total int64
	for _, position := range positions {
		if !position.IsClosed && position.MarketValue != nil && *position.MarketValue > 0 {
			total += *position.MarketValue
		}
	}
	weights := make(map[uuid.UUID]float64, len(positions))
	if total == 0 {
		return weights
	}
	for _, position := range positions {
		if !position.IsClosed && position.MarketValue != nil && *position.MarketValue > 0 {
			weights[position.ID] = float64(*position.MarketValue) / float64(total) * 100
		}
	}
	return weights
}
