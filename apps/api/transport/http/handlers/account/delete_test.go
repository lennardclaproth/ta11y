package account_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/lennardclaproth/ta11y/internal/account"
	"github.com/lennardclaproth/ta11y/internal/auth"
	"github.com/lennardclaproth/ta11y/internal/eventbus"
	"github.com/lennardclaproth/ta11y/internal/logging"
	accounthttp "github.com/lennardclaproth/ta11y/transport/http/handlers/account"
)

type failingBus struct{}

func (failingBus) Publish(context.Context, string, any, ...eventbus.PublishOption) error {
	return errors.New("bus closed")
}
func (failingBus) Subscribe(string, eventbus.HandlerFunc) (eventbus.Subscription, error) {
	return nil, nil
}
func (failingBus) Close() error { return nil }

type deleteStore struct {
	known   map[uuid.UUID]bool
	failure error
}

func (s *deleteStore) Create(context.Context, *account.Account) error    { return nil }
func (s *deleteStore) SetEmail(context.Context, uuid.UUID, string) error { return nil }
func (s *deleteStore) Delete(_ context.Context, id uuid.UUID) ([]string, error) {
	if s.failure != nil {
		return nil, s.failure
	}
	if !s.known[id] {
		return nil, account.ErrAccountNotFound
	}
	delete(s.known, id)
	return nil, nil
}

func TestDeleteMapsOutcomesToStatuses(t *testing.T) {
	admin, target := uuid.New(), uuid.New()

	cases := []struct {
		name    string
		path    string
		failure error
		want    int
	}{
		{"deleted", target.String(), nil, http.StatusNoContent},
		{"not a uuid", "not-a-uuid", nil, http.StatusBadRequest},
		{"unknown account", uuid.NewString(), nil, http.StatusNotFound},
		{"own account", admin.String(), nil, http.StatusConflict},
		{"store failure", target.String(), errors.New("database down"), http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &deleteStore{known: map[uuid.UUID]bool{admin: true, target: true}, failure: tc.failure}
			mux := http.NewServeMux()
			mux.Handle("DELETE /accounts/{account_id}", accounthttp.Delete(logging.NewSlogLogger(nil), account.NewCommands(store, nil)))

			req := httptest.NewRequest(http.MethodDelete, "/accounts/"+tc.path, nil)
			req = req.WithContext(auth.WithPrincipal(req.Context(), &auth.Principal{AccountID: admin, Admin: true}))
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)

			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d (body %s)", rec.Code, tc.want, rec.Body)
			}
		})
	}
}

// The erasure is done even when announcing it fails, so the caller is told it succeeded.
func TestDeleteSucceedsWhenTheAnnouncementFails(t *testing.T) {
	admin, target := uuid.New(), uuid.New()
	store := &deleteStore{known: map[uuid.UUID]bool{target: true}}
	mux := http.NewServeMux()
	mux.Handle("DELETE /accounts/{account_id}", accounthttp.Delete(logging.NewSlogLogger(nil), account.NewCommands(store, failingBus{})))

	req := httptest.NewRequest(http.MethodDelete, "/accounts/"+target.String(), nil)
	req = req.WithContext(auth.WithPrincipal(req.Context(), &auth.Principal{AccountID: admin, Admin: true}))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	if store.known[target] {
		t.Fatal("the account was not deleted")
	}
}

func TestDeleteRequiresASignedInCaller(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle("DELETE /accounts/{account_id}", accounthttp.Delete(logging.NewSlogLogger(nil), account.NewCommands(&deleteStore{}, nil)))

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/accounts/"+uuid.NewString(), nil))

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}
