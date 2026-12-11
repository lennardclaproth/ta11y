package account

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lennardclaproth/ta11y/internal/eventbus"
)

type deleteStore struct {
	deleted []uuid.UUID
	uploads []string
	err     error
}

func (s *deleteStore) Create(context.Context, *Account) error            { return nil }
func (s *deleteStore) SetEmail(context.Context, uuid.UUID, string) error { return nil }
func (s *deleteStore) Delete(_ context.Context, id uuid.UUID) ([]string, error) {
	if s.err != nil {
		return nil, s.err
	}
	s.deleted = append(s.deleted, id)
	return s.uploads, nil
}

func TestDeleteErasesAnotherAccount(t *testing.T) {
	store := &deleteStore{}
	admin, target := uuid.New(), uuid.New()

	if err := NewCommands(store, nil).Delete(t.Context(), admin, target); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(store.deleted) != 1 || store.deleted[0] != target {
		t.Fatalf("deleted = %v, want [%s]", store.deleted, target)
	}
}

func TestDeleteRefusesTheActorsOwnAccount(t *testing.T) {
	store := &deleteStore{}
	admin := uuid.New()

	err := NewCommands(store, nil).Delete(t.Context(), admin, admin)
	if !errors.Is(err, ErrCannotDeleteOwnAccount) {
		t.Fatalf("err = %v, want ErrCannotDeleteOwnAccount", err)
	}
	if len(store.deleted) != 0 {
		t.Fatalf("deleted = %v, want nothing", store.deleted)
	}
}

func TestDeleteReportsAMissingAccount(t *testing.T) {
	store := &deleteStore{err: ErrAccountNotFound}

	err := NewCommands(store, nil).Delete(t.Context(), uuid.New(), uuid.New())
	if !errors.Is(err, ErrAccountNotFound) {
		t.Fatalf("err = %v, want ErrAccountNotFound", err)
	}
}

type recordingBus struct {
	topics   []string
	payloads []any
	err      error
}

func (b *recordingBus) Publish(_ context.Context, topic string, payload any, _ ...eventbus.PublishOption) error {
	b.topics = append(b.topics, topic)
	b.payloads = append(b.payloads, payload)
	return b.err
}

func (b *recordingBus) Subscribe(string, eventbus.HandlerFunc) (eventbus.Subscription, error) {
	return nil, nil
}

func (b *recordingBus) Close() error { return nil }

func TestDeletePublishesDeleted(t *testing.T) {
	bus := &recordingBus{}
	target := uuid.New()

	store := &deleteStore{uploads: []string{"uploads/pending.csv"}}

	if err := NewCommands(store, bus).Delete(t.Context(), uuid.New(), target); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(bus.topics) != 1 || bus.topics[0] != TopicDeleted {
		t.Fatalf("published %v, want one %s", bus.topics, TopicDeleted)
	}
	if got, ok := bus.payloads[0].(Deleted); !ok || got.AccID != target || len(got.Uploads) != 1 || got.Uploads[0] != "uploads/pending.csv" {
		t.Fatalf("payload = %+v, want Deleted for %s with its upload", bus.payloads[0], target)
	}
}

func TestDeleteReportsAnUnannouncedDeletion(t *testing.T) {
	store := &deleteStore{}
	bus := &recordingBus{err: errors.New("bus closed")}

	err := NewCommands(store, bus).Delete(t.Context(), uuid.New(), uuid.New())
	if !errors.Is(err, ErrDeletionNotAnnounced) {
		t.Fatalf("err = %v, want ErrDeletionNotAnnounced", err)
	}
	if len(store.deleted) != 1 {
		t.Fatalf("deleted = %v, want the account deleted all the same", store.deleted)
	}
}
