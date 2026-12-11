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
	"github.com/lennardclaproth/ta11y/internal/logging"
	accounthttp "github.com/lennardclaproth/ta11y/transport/http/handlers/account"
)

type deleteStore struct {
	known   map[uuid.UUID]bool
	failure error
}

func (s *deleteStore) Create(context.Context, *account.Account) error    { return nil }
func (s *deleteStore) SetEmail(context.Context, uuid.UUID, string) error { return nil }
func (s *deleteStore) Delete(_ context.Context, id uuid.UUID) error {
	if s.failure != nil {
		return s.failure
	}
	if !s.known[id] {
		return account.ErrAccountNotFound
	}
	delete(s.known, id)
	return nil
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

func TestDeleteRequiresASignedInCaller(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle("DELETE /accounts/{account_id}", accounthttp.Delete(logging.NewSlogLogger(nil), account.NewCommands(&deleteStore{}, nil)))

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/accounts/"+uuid.NewString(), nil))

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}
