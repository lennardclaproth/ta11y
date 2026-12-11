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
	err     error
}

func (s *deleteStore) Create(context.Context, *Account) error            { return nil }
func (s *deleteStore) SetEmail(context.Context, uuid.UUID, string) error { return nil }
func (s *deleteStore) Delete(_ context.Context, id uuid.UUID) error {
	if s.err != nil {
		return s.err
	}
	s.deleted = append(s.deleted, id)
	return nil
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
}

func (b *recordingBus) Publish(_ context.Context, topic string, payload any, _ ...eventbus.PublishOption) error {
	b.topics = append(b.topics, topic)
	b.payloads = append(b.payloads, payload)
	return nil
}

func (b *recordingBus) Subscribe(string, eventbus.HandlerFunc) (eventbus.Subscription, error) {
	return nil, nil
}

func (b *recordingBus) Close() error { return nil }

func TestDeletePublishesDeleted(t *testing.T) {
	bus := &recordingBus{}
	target := uuid.New()

	if err := NewCommands(&deleteStore{}, bus).Delete(t.Context(), uuid.New(), target); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(bus.topics) != 1 || bus.topics[0] != TopicDeleted || bus.payloads[0] != (Deleted{AccID: target}) {
		t.Fatalf("published %v %v, want one %s for %s", bus.topics, bus.payloads, TopicDeleted, target)
	}
}
