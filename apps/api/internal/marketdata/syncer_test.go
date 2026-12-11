package marketdata

import (
	"context"
	"errors"
	"iter"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lennardclaproth/ta11y/internal/date"
)

// fakeSyncStore models the store's sync contract: a recorded range is a successful sync
// and clears the failure, MarkSyncFailed records one.
type fakeSyncStore struct {
	listing   *Listing
	rangeEnd  *time.Time
	failedAt  *time.Time
	lockCalls int
	insertErr error
}

func (f *fakeSyncStore) Listing(context.Context, uuid.UUID) (*Listing, error) { return f.listing, nil }
func (f *fakeSyncStore) SetAccumulatedRange(_ context.Context, _ uuid.UUID, _, to *time.Time) error {
	f.rangeEnd = to
	f.failedAt = nil
	return nil
}
func (f *fakeSyncStore) MarkSyncFailed(_ context.Context, _ uuid.UUID, at time.Time) error {
	f.failedAt = &at
	return nil
}
func (f *fakeSyncStore) TryAcquireSyncLock(context.Context, uuid.UUID) (time.Time, bool, error) {
	f.lockCalls++
	return time.Now(), true, nil
}
func (f *fakeSyncStore) ReleaseSyncLock(context.Context, uuid.UUID, time.Time) error { return nil }
func (f *fakeSyncStore) InsertEOD(context.Context, *EOD) error                       { return f.insertErr }

type fakeEODFetcher struct{ to *time.Time }

func (f *fakeEODFetcher) GetEOD(_ context.Context, _ []string, _, to *time.Time) iter.Seq2[EOD, error] {
	f.to = to
	return func(func(EOD, error) bool) {}
}

func TestSyncEOD_ClampsFutureEndToLatestBusinessDate(t *testing.T) {
	store := &fakeSyncStore{listing: &Listing{ID: uuid.New(), Symbol: "X", Source: SourceMarketStack}}
	fetcher := &fakeEODFetcher{}
	syncer := NewSyncer(store, map[Source]EODFetcher{SourceMarketStack: fetcher})

	future := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, err := syncer.SyncEOD(context.Background(), store.listing.ID, nil, &future); err != nil {
		t.Fatalf("SyncEOD: %v", err)
	}

	want := date.LatestBusinessDate(time.Now(), time.Local)
	if fetcher.to == nil || !fetcher.to.Equal(want) {
		t.Fatalf("fetched through %v, want %v", fetcher.to, want)
	}
	if store.rangeEnd == nil || !store.rangeEnd.Equal(want) {
		t.Fatalf("recorded accumulated end %v, want %v", store.rangeEnd, want)
	}
}

// scriptedEODFetcher yields its rows and then, when set, the error that ends the stream.
type scriptedEODFetcher struct {
	rows []EOD
	err  error
}

func (f scriptedEODFetcher) GetEOD(context.Context, []string, *time.Time, *time.Time) iter.Seq2[EOD, error] {
	return func(yield func(EOD, error) bool) {
		for _, row := range f.rows {
			if !yield(row, nil) {
				return
			}
		}
		if f.err != nil {
			yield(EOD{}, f.err)
		}
	}
}

func TestSyncEOD_FailedFetchLeavesTheAccumulatedRangeUntouched(t *testing.T) {
	cases := map[string]scriptedEODFetcher{
		"nothing fetched": {err: errors.New("invalid api key")},
		"stream cut short": {
			rows: []EOD{{Date: time.Now().AddDate(0, 0, -3), Close: 100}},
			err:  errors.New("rate limit reached"),
		},
	}
	for name, fetcher := range cases {
		t.Run(name, func(t *testing.T) {
			store := &fakeSyncStore{listing: &Listing{ID: uuid.New(), Symbol: "X", Source: SourceMarketStack}}
			syncer := NewSyncer(store, map[Source]EODFetcher{SourceMarketStack: fetcher})

			result, err := syncer.SyncEOD(context.Background(), store.listing.ID, nil, nil)
			if err != nil {
				t.Fatalf("SyncEOD: %v", err)
			}

			if len(result.FetchErrors) != 1 {
				t.Fatalf("want the fetch error reported, got %v", result.FetchErrors)
			}
			if result.InsertedCount != len(fetcher.rows) {
				t.Fatalf("want the %d fetched rows kept, inserted %d", len(fetcher.rows), result.InsertedCount)
			}
			if store.rangeEnd != nil {
				t.Fatalf("want the accumulated range left alone so the next read retries, got end %v", store.rangeEnd)
			}
			if store.failedAt == nil {
				t.Fatal("want the failure recorded so the retry waits out the cooldown")
			}
		})
	}
}

func TestSyncEOD_FailedInsertLeavesTheAccumulatedRangeUntouched(t *testing.T) {
	store := &fakeSyncStore{
		listing:   &Listing{ID: uuid.New(), Symbol: "X", Source: SourceMarketStack},
		insertErr: errors.New("disk full"),
	}
	fetcher := scriptedEODFetcher{rows: []EOD{{Date: time.Now().AddDate(0, 0, -3), Close: 100}}}
	syncer := NewSyncer(store, map[Source]EODFetcher{SourceMarketStack: fetcher})

	result, err := syncer.SyncEOD(context.Background(), store.listing.ID, nil, nil)
	if err != nil {
		t.Fatalf("SyncEOD: %v", err)
	}

	if len(result.InsertErrors) != 1 {
		t.Fatalf("want the insert error reported, got %v", result.InsertErrors)
	}
	if store.rangeEnd != nil {
		t.Fatalf("want the day that failed to insert fetched again, got accumulated end %v", store.rangeEnd)
	}
	if store.failedAt == nil {
		t.Fatal("want the failure recorded")
	}
}

func TestSyncEOD_SuccessClearsAnEarlierFailure(t *testing.T) {
	earlier := time.Now().Add(-2 * SyncRetryCooldown)
	store := &fakeSyncStore{
		listing:  &Listing{ID: uuid.New(), Symbol: "X", Source: SourceMarketStack},
		failedAt: &earlier,
	}
	fetcher := scriptedEODFetcher{rows: []EOD{{Date: time.Now().AddDate(0, 0, -3), Close: 100}}}
	syncer := NewSyncer(store, map[Source]EODFetcher{SourceMarketStack: fetcher})

	if _, err := syncer.SyncEOD(context.Background(), store.listing.ID, nil, nil); err != nil {
		t.Fatalf("SyncEOD: %v", err)
	}

	if store.rangeEnd == nil {
		t.Fatal("want the accumulated range recorded")
	}
	if store.failedAt != nil {
		t.Fatalf("want the earlier failure cleared, still %v", store.failedAt)
	}
}
