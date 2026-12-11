package marketdata

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"time"

	"github.com/google/uuid"
	"github.com/lennardclaproth/ta11y/internal/date"
)

type EODFetcher interface {
	GetEOD(ctx context.Context, symbols []string, from, to *time.Time) iter.Seq2[EOD, error]
}

const (
	// SyncRetryCooldown is how long a listing whose last sync failed is left alone. A
	// rejected key or a rate limit fails the same way on the next read, and every attempt
	// can cost provider quota (a fresh listing refetches its whole history).
	SyncRetryCooldown = time.Hour
	// SyncLockStaleAfter is how long a sync lock is honoured. A process killed mid-sync,
	// or a release that timed out, never clears its lock; the next sync after this takes
	// it over.
	SyncLockStaleAfter = 10 * time.Minute
)

// SyncStore reads a listing and persists EOD sync progress.
type SyncStore interface {
	// Listing returns the listing (including provider) for the given id.
	Listing(ctx context.Context, id uuid.UUID) (*Listing, error)
	// SetAccumulatedRange records a successful sync: the accumulated window, and no failure.
	SetAccumulatedRange(ctx context.Context, id uuid.UUID, from, to *time.Time) error
	// MarkSyncFailed records when a sync failed, which starts its SyncRetryCooldown.
	MarkSyncFailed(ctx context.Context, id uuid.UUID, at time.Time) error
	// TryAcquireSyncLock takes the listing's sync lock when it is free or older than
	// SyncLockStaleAfter, and returns when it was taken: the token that releases it.
	TryAcquireSyncLock(ctx context.Context, id uuid.UUID) (lockedAt time.Time, acquired bool, err error)
	// ReleaseSyncLock releases the lock taken at lockedAt. It leaves a lock that another
	// sync has since taken over alone.
	ReleaseSyncLock(ctx context.Context, id uuid.UUID, lockedAt time.Time) error
	InsertEOD(ctx context.Context, eod *EOD) error
}

type Syncer struct {
	ss  SyncStore
	efs map[Source]EODFetcher
}

// NewSyncer creates an EOD syncer using fetchers keyed by listing source.
func NewSyncer(ss SyncStore, fetchers map[Source]EODFetcher) *Syncer {
	if fetchers == nil {
		fetchers = map[Source]EODFetcher{}
	}
	return &Syncer{ss: ss, efs: fetchers}
}

type SyncEODResult struct {
	ListingID     uuid.UUID
	Symbol        string
	FetchedCount  int
	InsertedCount int
	FetchErrors   []error
	InsertErrors  []error
	AccumError    error
}

// TODO: Wrap in go routine, implement worker pool and queue
func (s *Syncer) SyncEOD(ctx context.Context, lsID uuid.UUID, from, to *time.Time) (result *SyncEODResult, err error) {
	// Acquire sync lock, this ensures that only one sync can be in progress.
	// The acquiring of the lock is an atomic operation, returning an error if the lock is
	// already held, which means another sync is in progress.
	lockedAt, acquired, err := s.ss.TryAcquireSyncLock(ctx, lsID)
	if err != nil {
		return nil, fmt.Errorf("sync eod: failed to execute sync lock: %w", err)
	}
	if !acquired {
		return nil, fmt.Errorf("sync eod: failed to acquire lock: %w", ErrSyncInProgress)
	}
	// Considering the defer func is registered here we can
	// assume that the lock has been acquired.
	defer func() {
		// Ensure we always clear the syncing flag, even if the request context is canceled.
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		if releaseErr := s.ss.ReleaseSyncLock(cleanupCtx, lsID, lockedAt); releaseErr != nil {
			err = errors.Join(
				err,
				fmt.Errorf("sync eod: %w: %w", ErrReleaseSyncLock, releaseErr),
			)
		}
	}()
	// Get most up to date listing data
	listing, err := s.ss.Listing(ctx, lsID)
	if err != nil {
		return nil, fmt.Errorf("sync eod: failed to get listing: %w", err)
	}
	if listing == nil {
		return nil, fmt.Errorf("sync eod: %w", ErrListingNotFound)
	}

	result = &SyncEODResult{
		ListingID: listing.ID,
		Symbol:    listing.Symbol,
	}

	// If from is nil it means there is no override on the accumulation date
	// so we should continue accumulating from the last accumulated date, which is the accumulated end date.
	if from == nil {
		// Accumulated end defaults to nil so we can safely pass this
		// it is important to note that if accumulated end is nil, the MarketStackClient will not include the
		// date_from parameter in the request, which will cause MarketStack to return all available data for the symbol.
		// This is desired.
		from = listing.AccumulatedEnd
	}
	// Accumulate only through the latest completed business date (exclude today). A later
	// end would be recorded as accumulated and stop the listing from ever refreshing.
	latestCompletedBusinessDate := date.LatestBusinessDate(time.Now(), time.Local)
	if to == nil || to.After(latestCompletedBusinessDate) {
		to = &latestCompletedBusinessDate
	}
	// Find EOD fetcher for listing source
	c, ok := s.efs[listing.Source]
	if !ok {
		return nil, fmt.Errorf("sync eod: failed to find fetcher for listing source %s", listing.Source)
	}
	// Fetch EOD data from the EOD fetcher and persist it, this will return an error for each individual day that fails to
	// fetch or persist, but will continue processing the rest of the data.
	for eod, fetchErr := range c.GetEOD(ctx, []string{listing.Symbol}, from, to) {
		if fetchErr != nil {
			result.FetchErrors = append(result.FetchErrors, fetchErr)
			continue
		}
		result.FetchedCount++
		eod.ListingID = listing.ID

		// TODO: implement batch insert
		if insertErr := s.ss.InsertEOD(ctx, &eod); insertErr != nil {
			result.InsertErrors = append(result.InsertErrors, insertErr)
			continue
		}
		result.InsertedCount++
	}
	// A fetch error ends the provider stream and an insert error drops a day, so the window is
	// incomplete: keep the old range so a retry after the cooldown fetches it again. Rows already
	// inserted stay, and re-inserting them is a no-op.
	if len(result.FetchErrors) > 0 || len(result.InsertErrors) > 0 {
		if markErr := s.ss.MarkSyncFailed(ctx, lsID, time.Now().UTC()); markErr != nil {
			result.AccumError = markErr
		}
		return result, nil
	}
	if rangeErr := s.ss.SetAccumulatedRange(ctx, lsID, from, to); rangeErr != nil {
		result.AccumError = rangeErr
	}
	return result, nil
}
