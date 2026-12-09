package marketdata

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lennardclaproth/ta11y/internal/sorting"
)

// eodStore serves one listing and its stored rows. ShouldAccumulate is left to the nil
// embedded interface, so a read that starts a sync panics.
type eodStore struct {
	QueryStore
	listing *Listing
	rows    []*EOD
}

func (s *eodStore) Get(context.Context, uuid.UUID) (*Listing, error) { return s.listing, nil }
func (s *eodStore) GetEODForListing(context.Context, uuid.UUID, *time.Time, *time.Time, *int, *int, string) ([]*EOD, error) {
	return s.rows, nil
}
func (s *eodStore) CountEODByListing(context.Context, uuid.UUID, *time.Time, *time.Time) (int, error) {
	return len(s.rows), nil
}

func TestStoredEODByListing_ReadsWithoutSyncingAStaleListing(t *testing.T) {
	listing := staleListing()
	ss := &fakeSyncStore{listing: listing}
	store := &eodStore{listing: listing, rows: []*EOD{{Date: time.Now().AddDate(0, 0, -3), Close: 100}}}
	queries := NewQueries(store, NewSyncer(ss, map[Source]EODFetcher{SourceMarketStack: scriptedEODFetcher{}}))

	res, err := queries.StoredEODByListing(context.Background(), listing.ID, nil, nil, 0, 0, sorting.ASC)
	if err != nil {
		t.Fatalf("StoredEODByListing: %v", err)
	}

	if len(res.Data) != 1 || res.Metadata.TotalCount != 1 {
		t.Fatalf("want the one stored row, got %d rows of %d", len(res.Data), res.Metadata.TotalCount)
	}
	if ss.lockCalls != 0 {
		t.Fatalf("want no sync, got %d lock calls", ss.lockCalls)
	}
}

func TestStoredEODByListing_RefusesAnInactiveListing(t *testing.T) {
	listing := staleListing()
	listing.Active = false
	queries := NewQueries(&eodStore{listing: listing}, nil)

	if _, err := queries.StoredEODByListing(context.Background(), listing.ID, nil, nil, 0, 0, sorting.ASC); err == nil {
		t.Fatal("want an inactive listing refused")
	}
}

func TestStoredEODByListing_UnknownListing(t *testing.T) {
	queries := NewQueries(&eodStore{}, nil)

	_, err := queries.StoredEODByListing(context.Background(), uuid.New(), nil, nil, 0, 0, sorting.ASC)
	if !errors.Is(err, ErrListingNotFound) {
		t.Fatalf("want ErrListingNotFound, got %v", err)
	}
}

func TestGetEODByListing_DoesNotSyncWithinTheCooldown(t *testing.T) {
	listing := staleListing()
	failed := time.Now().Add(-time.Minute)
	listing.SyncFailedAt = &failed
	ss := &fakeSyncStore{listing: listing}
	queries := NewQueries(&eodStore{listing: listing}, NewSyncer(ss, map[Source]EODFetcher{SourceMarketStack: scriptedEODFetcher{}}))

	if _, err := queries.GetEODByListing(context.Background(), listing.ID, nil, nil, 0, 0, sorting.ASC); err != nil {
		t.Fatalf("GetEODByListing: %v", err)
	}

	if ss.lockCalls != 0 {
		t.Fatalf("want no sync within the cooldown, got %d lock calls", ss.lockCalls)
	}
}
