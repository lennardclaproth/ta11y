package marketdata

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// refreshStore serves one listing to Commands. The embedded interface is nil: a call
// RefreshEOD should not make panics.
type refreshStore struct {
	CommandStore
	listing         *Listing
	accumulateCalls int
}

func (s *refreshStore) Get(context.Context, uuid.UUID) (*Listing, error) { return s.listing, nil }
func (s *refreshStore) ShouldAccumulate(context.Context, uuid.UUID, bool) error {
	s.accumulateCalls++
	return nil
}

// staleListing is an active API listing that has never been synced.
func staleListing() *Listing {
	return &Listing{ID: uuid.New(), Symbol: "X", Active: true, Source: SourceMarketStack}
}

func newRefreshCommands(listing *Listing, fetcher EODFetcher) (*Commands, *refreshStore, *fakeSyncStore) {
	cs := &refreshStore{listing: listing}
	ss := &fakeSyncStore{listing: listing}
	return NewCommands(cs, NewSyncer(ss, map[Source]EODFetcher{SourceMarketStack: fetcher})), cs, ss
}

func TestRefreshEOD_SyncsAStaleListing(t *testing.T) {
	commands, cs, ss := newRefreshCommands(staleListing(), scriptedEODFetcher{})

	if err := commands.RefreshEOD(context.Background(), uuid.New()); err != nil {
		t.Fatalf("RefreshEOD: %v", err)
	}

	if cs.accumulateCalls != 1 || ss.lockCalls != 1 {
		t.Fatalf("want one sync, got %d accumulate and %d lock calls", cs.accumulateCalls, ss.lockCalls)
	}
}

func TestRefreshEOD_LeavesAListingAlone(t *testing.T) {
	now := time.Now()
	recent := now.Add(-time.Minute)
	upToDate := now.AddDate(0, 0, 1)
	cases := map[string]func(*Listing){
		"inactive": func(l *Listing) { l.Active = false },
		"manual provider": func(l *Listing) {
			l.Provider = Provider{IngestionMode: ProviderIngestionModeManual}
		},
		"syncing": func(l *Listing) {
			l.Syncing = true
			l.SyncStartedAt = &recent
		},
		"up to date":      func(l *Listing) { l.AccumulatedEnd = &upToDate },
		"within cooldown": func(l *Listing) { l.SyncFailedAt = &recent },
	}
	for name, adjust := range cases {
		t.Run(name, func(t *testing.T) {
			listing := staleListing()
			adjust(listing)
			commands, cs, ss := newRefreshCommands(listing, scriptedEODFetcher{})

			if err := commands.RefreshEOD(context.Background(), listing.ID); err != nil {
				t.Fatalf("RefreshEOD: %v", err)
			}

			if cs.accumulateCalls != 0 || ss.lockCalls != 0 {
				t.Fatalf("want no sync, got %d accumulate and %d lock calls", cs.accumulateCalls, ss.lockCalls)
			}
		})
	}
}

func TestRefreshEOD_RetriesAfterTheCooldownAndTakesOverAStaleLock(t *testing.T) {
	cases := map[string]func(*Listing){
		"cooldown over": func(l *Listing) {
			failed := time.Now().Add(-SyncRetryCooldown - time.Minute)
			l.SyncFailedAt = &failed
		},
		"stale lock": func(l *Listing) {
			started := time.Now().Add(-SyncLockStaleAfter - time.Minute)
			l.Syncing = true
			l.SyncStartedAt = &started
		},
		"lock without a start time": func(l *Listing) { l.Syncing = true },
	}
	for name, adjust := range cases {
		t.Run(name, func(t *testing.T) {
			listing := staleListing()
			adjust(listing)
			commands, _, ss := newRefreshCommands(listing, scriptedEODFetcher{})

			if err := commands.RefreshEOD(context.Background(), listing.ID); err != nil {
				t.Fatalf("RefreshEOD: %v", err)
			}

			if ss.lockCalls != 1 {
				t.Fatalf("want the sync attempted, got %d lock calls", ss.lockCalls)
			}
		})
	}
}

func TestRefreshEOD_ReturnsEverySyncFailure(t *testing.T) {
	fetchErr := errors.New("rate limit reached")
	insertErr := errors.New("disk full")
	listing := staleListing()
	cs := &refreshStore{listing: listing}
	ss := &fakeSyncStore{listing: listing, insertErr: insertErr}
	fetcher := scriptedEODFetcher{rows: []EOD{{Date: time.Now().AddDate(0, 0, -3), Close: 100}}, err: fetchErr}
	commands := NewCommands(cs, NewSyncer(ss, map[Source]EODFetcher{SourceMarketStack: fetcher}))

	err := commands.RefreshEOD(context.Background(), listing.ID)

	if !errors.Is(err, fetchErr) || !errors.Is(err, insertErr) {
		t.Fatalf("want both the fetch and the insert error returned, got %v", err)
	}
}

func TestRefreshEOD_UnknownListing(t *testing.T) {
	commands, _, _ := newRefreshCommands(nil, scriptedEODFetcher{})

	if err := commands.RefreshEOD(context.Background(), uuid.New()); !errors.Is(err, ErrListingNotFound) {
		t.Fatalf("want ErrListingNotFound, got %v", err)
	}
}
