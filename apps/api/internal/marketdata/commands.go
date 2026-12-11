package marketdata

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/lennardclaproth/ta11y/internal/money"
)

// CommandStore persists market-data listings, EOD datapoints, and providers.
type CommandStore interface {
	Get(ctx context.Context, lsID uuid.UUID) (*Listing, error)
	Create(ctx context.Context, listing *Listing) error
	Update(ctx context.Context, listing *Listing) error
	Delete(ctx context.Context, lsID uuid.UUID) error
	// CountPortfolioUsage reports how many portfolio rows point at a listing. It lives on
	// this interface rather than being read from the portfolio feature because the only
	// caller is DeleteListing, which needs the answer to decide whether the delete is safe.
	CountPortfolioUsage(ctx context.Context, lsID uuid.UUID) (int, error)
	CreateEODs(ctx context.Context, eods []*EOD) (int, error)
	CreateProvider(ctx context.Context, provider *Provider) error
	ShouldAccumulate(ctx context.Context, lsID uuid.UUID, val bool) error
}

// Commands exposes market-data write-side use cases.
type Commands struct {
	cs CommandStore
	s  *Syncer
}

// NewCommands creates market-data write-side use cases.
func NewCommands(cs CommandStore, s *Syncer) *Commands {
	return &Commands{cs: cs, s: s}
}

// CreateProvider persists provider metadata through the market-data feature boundary.
func (c *Commands) CreateProvider(ctx context.Context, provider *Provider) error {
	if err := c.cs.CreateProvider(ctx, provider); err != nil {
		return fmt.Errorf("create provider: %w", err)
	}
	return nil
}

// PriceSync selects whether creating a listing immediately backfills its price
// history. Backfilling is a synchronous, paged provider fetch, so adopting a batch
// of catalogue entries must defer it rather than firing one full history sync per
// entry.
type PriceSync bool

const (
	// SyncPricesNow backfills price history before returning.
	SyncPricesNow PriceSync = true
	// DeferPriceSync leaves the listing with no accumulated range, so the first
	// end-of-day read triggers the backfill instead.
	DeferPriceSync PriceSync = false
)

// CreateListing creates a new listing and persists it.
func (c *Commands) CreateListing(
	ctx context.Context,
	symbol, name string,
	source Source,
	priceSync PriceSync,
	options ...ListingOption,
) (*Listing, error) {
	listing, err := NewListing(symbol, name, source, options...)
	if err != nil {
		return nil, fmt.Errorf("create listing: failed to create listing: %w", err)
	}
	err = c.cs.Create(ctx, listing)
	if errors.Is(err, ErrListingAlreadyExists) {
		return nil, fmt.Errorf("create listing: %w", err)
	}

	if err != nil {
		return nil, fmt.Errorf("create listing: failed to persist listing: %w", err)
	}

	// A manual-ingestion source has nothing to fetch, and a deferred sync is picked
	// up by the first EOD read because the listing has no accumulated range yet.
	if listing.Source.IsManualIngestion() || priceSync == DeferPriceSync {
		return listing, nil
	}
	// Best effort: a failed backfill leaves the listing with no accumulated range, so the
	// first end-of-day read retries it. Creating the listing is the operation the caller
	// asked for and it has already succeeded, so a provider hiccup must not fail it.
	_, _ = c.s.SyncEOD(ctx, listing.ID, nil, nil)
	return listing, nil
}

// RefreshEOD brings a stale listing's stored end-of-day series up to the latest
// completed business day. A manual-ingestion or inactive listing, one that is already
// current, one another sync is busy with, and one whose last sync failed within
// SyncRetryCooldown are left alone. Unlike the best-effort refresh on read, a failed
// sync is returned so the caller can report it.
//
// It must not run inside a database transaction: the sync lock is released on a
// separate connection, which would wait on the transaction's row lock and leave the
// listing marked as syncing once the transaction commits.
func (c *Commands) RefreshEOD(ctx context.Context, listingID uuid.UUID) error {
	ls, err := c.cs.Get(ctx, listingID)
	if err != nil {
		return fmt.Errorf("refresh eod: failed to get listing: %w", err)
	}
	if ls == nil {
		return fmt.Errorf("refresh eod: %w", ErrListingNotFound)
	}
	now := time.Now()
	if !ls.Active || ls.Provider.IsManualIngestion() || ls.syncLockHeld(now) || !ls.eodBehind(now) ||
		ls.syncCoolingDown(now) || c.s == nil {
		return nil
	}
	if err := c.cs.ShouldAccumulate(ctx, ls.ID, true); err != nil {
		return fmt.Errorf("refresh eod: %w: %w", ErrShouldAccumulateFailed, err)
	}
	result, err := c.s.SyncEOD(ctx, ls.ID, nil, nil)
	if errors.Is(err, ErrSyncInProgress) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("refresh eod: %w", err)
	}
	if err := errors.Join(slices.Concat(result.FetchErrors, result.InsertErrors, []error{result.AccumError})...); err != nil {
		return fmt.Errorf("refresh eod: %w", err)
	}
	return nil
}

// UpdateListingFields updates only the provided listing fields.
func (c *Commands) UpdateListingFields(
	ctx context.Context,
	id uuid.UUID,
	description, exchange, region, currency, isin, ticker, typ *string,
) (*Listing, error) {
	if description == nil && exchange == nil && region == nil && currency == nil && isin == nil && ticker == nil && typ == nil {
		return nil, ErrNoListingFieldsToUpdate
	}
	listing, err := c.cs.Get(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("UpdateListingFields failed to fetch listing: %w", err)
	}
	if listing == nil {
		return nil, ErrListingNotFound
	}

	if description != nil {
		listing.Description = description
	}
	if exchange != nil {
		listing.Exchange = exchange
	}
	if region != nil {
		listing.Region = region
	}
	if isin != nil {
		listing.ISIN = isin
	}
	if ticker != nil {
		listing.Ticker = ticker
	}
	if typ != nil {
		listing.Type = typ
	}
	if currency != nil {
		cur := money.Currency(*currency)
		if !cur.IsValid() {
			return nil, ErrInvalidListingCurrency
		}
		listing.Currency = &cur
	}

	if err := c.cs.Update(ctx, listing); err != nil {
		return nil, fmt.Errorf("update listing fields: failed to persist listing: %w", err)
	}
	return listing, nil
}

// EODInput is one parsed EOD datapoint awaiting persistence for a listing.
type EODInput struct {
	Date   time.Time
	Open   float64
	Close  float64
	High   float64
	Low    float64
	Volume int64
}

// CreateEODsResult reports the outcome of a batch EOD create.
type CreateEODsResult struct {
	// Imported is the number of datapoints newly inserted.
	Imported int
	// Duplicates is the number skipped because they already existed.
	Duplicates int
}

// CreateEODs builds EOD datapoints for a listing and persists them with a single bulk
// insert, skipping and counting datapoints that already exist.
// DeleteListing removes a listing that nothing in a portfolio depends on.
//
// The delete is refused rather than cascaded. Every listing FK is either ON DELETE
// CASCADE (position snapshots, end-of-day prices, upload records) or SET NULL (open
// positions), so deleting one that is in use silently destroys an account's valuation
// history and orphans its holdings -- damage the UI cannot undo and the user did not
// ask for. Price history is not counted: it is the listing's own derived data and is
// re-fetchable from the provider, so it goes with the listing.
func (c *Commands) DeleteListing(ctx context.Context, id uuid.UUID) error {
	listing, err := c.cs.Get(ctx, id)
	if err != nil {
		return fmt.Errorf("delete listing: failed to fetch listing: %w", err)
	}
	if listing == nil {
		return ErrListingNotFound
	}

	used, err := c.cs.CountPortfolioUsage(ctx, id)
	if err != nil {
		return fmt.Errorf("delete listing: failed to check portfolio usage: %w", err)
	}
	if used > 0 {
		return fmt.Errorf("%w: %d portfolio rows reference %s", ErrListingInUse, used, listing.Symbol)
	}

	if err := c.cs.Delete(ctx, id); err != nil {
		return fmt.Errorf("delete listing: failed to delete listing: %w", err)
	}
	return nil
}

func (c *Commands) CreateEODs(ctx context.Context, listingID uuid.UUID, symbol string, inputs []EODInput) (CreateEODsResult, error) {
	if len(inputs) == 0 {
		return CreateEODsResult{}, nil
	}

	eods := make([]*EOD, 0, len(inputs))
	for _, in := range inputs {
		// Manually uploaded end-of-day files carry prices only, no corporate actions,
		// so every row reports the neutral split factor.
		eod, err := NewEOD(symbol, in.Date, in.Open, in.Close, in.High, in.Low, in.Volume, 1)
		if err != nil {
			return CreateEODsResult{}, fmt.Errorf("create eods: %w", err)
		}
		eod.ListingID = listingID
		eods = append(eods, &eod)
	}

	inserted, err := c.cs.CreateEODs(ctx, eods)
	if err != nil {
		return CreateEODsResult{}, fmt.Errorf("create eods: %w", err)
	}

	return CreateEODsResult{
		Imported:   inserted,
		Duplicates: len(eods) - inserted,
	}, nil
}
