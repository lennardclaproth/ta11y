package portfolio

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/lennardclaproth/ta11y/internal/date"
	"github.com/lennardclaproth/ta11y/internal/marketdata"
	"github.com/lennardclaproth/ta11y/internal/money"
	"github.com/lennardclaproth/ta11y/internal/sorting"
)

// Queries exposes portfolio read-side use cases.
type Queries struct {
	qs  QueryStore
	mdq listingResolver
}

// QueryStore reads portfolio snapshots and positions.
type QueryStore interface {
	SnapshotsForAccount(ctx context.Context, accountID uuid.UUID, limit, offset *int, from, to *time.Time, sort *sorting.Direction) ([]*PortfolioSnapshot, error)
	PositionsWithLatestSnapshot(ctx context.Context, accID uuid.UUID, includeClosed bool) ([]*PositionWithLatestSnapshot, error)
	// PositionWithLatestSnapshot returns one of the account's positions, nil when it holds none with that id.
	PositionWithLatestSnapshot(ctx context.Context, accID, positionID uuid.UUID) (*PositionWithLatestSnapshot, error)
	ImportedProducts(ctx context.Context, accountID, importID uuid.UUID) ([]ImportedProduct, error)
	PositionSnapshots(ctx context.Context, accountID, positionID uuid.UUID, limit *int, from, to *time.Time, sort *sorting.Direction) ([]*PositionSnapshot, error)
	FetchForAccount(ctx context.Context, query TransactionListQuery) (*TransactionListResult, error)
}

// listingResolver answers the same question the rebuild asks when it links a position:
// which listing, exactly, is this instrument?
type listingResolver interface {
	ListingByIdentity(ctx context.Context, isin, symbol string) (*marketdata.Listing, error)
}

// ImportedProduct is one distinct instrument an import contributed, with how many of
// the import's rows mentioned it.
type ImportedProduct struct {
	Name         string  `db:"name"`
	ISIN         *string `db:"isin"`
	Symbol       *string `db:"symbol"`
	Transactions int     `db:"transactions"`
}

// NewQueries creates portfolio read-side use cases.
func NewQueries(qs QueryStore, mdq listingResolver) *Queries {
	return &Queries{
		qs:  qs,
		mdq: mdq,
	}
}

// UnlinkedProducts returns the instruments an import brought in that no listing
// matches, so a caller can say which products are held but do not yet count towards
// performance. It resolves against the same exact identity the rebuild links on, so a
// product disappears from this list once its listing exists and the portfolio is
// rebuilt.
func (q *Queries) UnlinkedProducts(ctx context.Context, accountID, importID uuid.UUID) ([]ImportedProduct, error) {
	products, err := q.qs.ImportedProducts(ctx, accountID, importID)
	if err != nil {
		return nil, fmt.Errorf("portfolio unlinked products: %w", err)
	}
	unlinked := make([]ImportedProduct, 0, len(products))
	for _, product := range products {
		listing, err := q.mdq.ListingByIdentity(ctx, normalizedID(product.ISIN), normalizedID(product.Symbol))
		if err != nil {
			return nil, fmt.Errorf("portfolio unlinked products: resolve listing: %w", err)
		}
		if listing == nil {
			unlinked = append(unlinked, product)
		}
	}
	return unlinked, nil
}

// SnapshotsForAccount returns portfolio snapshots for the given account.
// When limit, offset, from and to are nil, it returns all snapshots using the store's default ordering.
func (q *Queries) SnapshotsForAccount(
	ctx context.Context,
	accountID uuid.UUID,
	limit, offset *int,
	from, to *time.Time,
	sort *sorting.Direction,
) ([]*PortfolioSnapshot, error) {
	return q.qs.SnapshotsForAccount(ctx, accountID, limit, offset, from, to, sort)
}

// PositionsForAccount returns account positions with their latest snapshot metadata.
func (q *Queries) PositionsForAccount(
	ctx context.Context,
	accountID uuid.UUID,
	includeClosed bool,
) ([]*PositionWithLatestSnapshot, error) {
	positions, err := q.qs.PositionsWithLatestSnapshot(ctx, accountID, includeClosed)
	if err != nil {
		return nil, fmt.Errorf("portfolio positions: %w", err)
	}
	if positions == nil {
		return []*PositionWithLatestSnapshot{}, nil
	}
	return positions, nil
}

// Transactions returns one page of the account's portfolio transactions.
func (q *Queries) Transactions(ctx context.Context, query TransactionListQuery) (*TransactionListResult, error) {
	result, err := q.qs.FetchForAccount(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("portfolio transactions: %w", err)
	}
	if result == nil {
		return &TransactionListResult{}, nil
	}
	return result, nil
}

// Overview is the portfolio over a period, plus the open positions its figures leave out
// because they have no price. Those counts are the current state, not the period's.
type Overview struct {
	// Period is nil when the account has no snapshots in the period.
	Period *PortfolioPeriod
	// Unlinked positions match no listing.
	UnlinkedPositions int
	UnlinkedCostBasis money.Price
	// Unpriced positions are linked to a listing that has no prices for them yet.
	UnpricedPositions int
	UnpricedCostBasis money.Price
}

// Overview summarizes the account's portfolio between from and to (both optional,
// inclusive days).
func (q *Queries) Overview(ctx context.Context, accountID uuid.UUID, from, to *time.Time) (*Overview, error) {
	baseline, snapshots, err := q.snapshotsWithBaseline(ctx, accountID, from, to)
	if err != nil {
		return nil, fmt.Errorf("portfolio overview: %w", err)
	}
	positions, err := q.PositionsForAccount(ctx, accountID, false)
	if err != nil {
		return nil, fmt.Errorf("portfolio overview: %w", err)
	}
	overview := &Overview{Period: SummarizePortfolio(baseline, snapshots)}
	for _, position := range positions {
		switch {
		case position.Unlinked():
			overview.UnlinkedPositions++
			overview.UnlinkedCostBasis += position.CostBasis
		case position.Unpriced():
			overview.UnpricedPositions++
			overview.UnpricedCostBasis += position.CostBasis
		}
	}
	return overview, nil
}

// Development returns the account's daily portfolio series between from and to (both
// optional, inclusive days), with the time-weighted return chained from the start.
func (q *Queries) Development(ctx context.Context, accountID uuid.UUID, from, to *time.Time) ([]DevelopmentPoint, error) {
	baseline, snapshots, err := q.snapshotsWithBaseline(ctx, accountID, from, to)
	if err != nil {
		return nil, fmt.Errorf("portfolio development: %w", err)
	}
	return DevelopmentSeries(baseline, snapshots), nil
}

// PositionReturn is one position with its result over a period.
type PositionReturn struct {
	Position *PositionWithLatestSnapshot
	// Period is nil when the position has no snapshots in the period, which is always
	// the case for an unlinked position.
	Period *PositionPeriod
}

// PositionReturn summarizes one of the account's positions between from and to (both
// optional, inclusive days). It returns ErrPositionNotFound when the account holds no
// such position.
func (q *Queries) PositionReturn(ctx context.Context, accountID, positionID uuid.UUID, from, to *time.Time) (*PositionReturn, error) {
	position, err := q.qs.PositionWithLatestSnapshot(ctx, accountID, positionID)
	if err != nil {
		return nil, fmt.Errorf("portfolio position return: %w", err)
	}
	if position == nil {
		return nil, ErrPositionNotFound
	}
	result := &PositionReturn{Position: position}
	if position.Unlinked() {
		return result, nil
	}

	to = endOfDay(to)
	var baseline *PositionSnapshot
	if from != nil {
		before := from.Add(-time.Nanosecond)
		one, desc := 1, sorting.DESC
		previous, err := q.qs.PositionSnapshots(ctx, accountID, positionID, &one, nil, &before, &desc)
		if err != nil {
			return nil, fmt.Errorf("portfolio position return: baseline: %w", err)
		}
		if len(previous) > 0 {
			baseline = previous[0]
		}
	}
	asc := sorting.ASC
	snapshots, err := q.qs.PositionSnapshots(ctx, accountID, positionID, nil, from, to, &asc)
	if err != nil {
		return nil, fmt.Errorf("portfolio position return: %w", err)
	}
	result.Period = SummarizePosition(baseline, snapshots)
	return result, nil
}

// snapshotsWithBaseline returns the account snapshots between from and to, ascending,
// together with the last snapshot before from. Changes within the period are measured
// from that baseline; it is nil when from is nil or nothing precedes it.
func (q *Queries) snapshotsWithBaseline(ctx context.Context, accountID uuid.UUID, from, to *time.Time) (*PortfolioSnapshot, []*PortfolioSnapshot, error) {
	to = endOfDay(to)
	var baseline *PortfolioSnapshot
	if from != nil {
		before := from.Add(-time.Nanosecond)
		one, desc := 1, sorting.DESC
		previous, err := q.qs.SnapshotsForAccount(ctx, accountID, &one, nil, nil, &before, &desc)
		if err != nil {
			return nil, nil, fmt.Errorf("baseline snapshot: %w", err)
		}
		if len(previous) > 0 {
			baseline = previous[0]
		}
	}
	asc := sorting.ASC
	snapshots, err := q.qs.SnapshotsForAccount(ctx, accountID, nil, nil, from, to, &asc)
	if err != nil {
		return nil, nil, fmt.Errorf("snapshots: %w", err)
	}
	return baseline, snapshots, nil
}

// endOfDay widens an inclusive last day to its final instant.
func endOfDay(to *time.Time) *time.Time {
	if to == nil {
		return nil
	}
	end := date.EndOfDayUTC(*to)
	return &end
}
