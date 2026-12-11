package account

import (
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/lennardclaproth/ta11y/internal/account"
	"github.com/lennardclaproth/ta11y/internal/logging"
	httpx "github.com/lennardclaproth/ta11y/transport/http"
)

// Delete erases an account and everything held for it, on a person's erasure request.
//
// @Summary     Delete account
// @Description Erases the account with its sessions, identities, connected apps, ledger, portfolio (manual trades included), assets, wealth goal and import records. Administrators only; the account you are signed in with cannot be deleted. Remove the address from the allowlist too, or signing in again creates a new, empty account.
// @Tags        accounts
// @Param       account_id path string true "Account id"
// @Success     204 {string} string "Deleted"
// @Failure     400 {object} map[string]string
// @Failure     401 {object} map[string]string
// @Failure     403 {object} map[string]string
// @Failure     404 {object} map[string]string
// @Failure     409 {object} map[string]string
// @Failure     500 {object} map[string]string
// @Router      /accounts/{account_id} [delete]
func Delete(log logging.Logger, commands *account.Commands) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		actorID, ok := httpx.AccountID(w, r)
		if !ok {
			return
		}
		id, err := uuid.Parse(r.PathValue("account_id"))
		if err != nil {
			_ = httpx.JSONEncode(w, http.StatusBadRequest, map[string]string{"account_id": "account_id must be a valid UUID"})
			return
		}
		err = commands.Delete(r.Context(), actorID, id)
		if errors.Is(err, account.ErrDeletionNotAnnounced) {
			// The erasure itself is done; only its follow-ups (closing websockets, removing
			// unfinished uploads) did not run, which an operator has to finish.
			log.Error(r.Context(), "delete account: deletion not announced", err, "account_id", id.String())
			err = nil
		}
		if err != nil {
			switch {
			case errors.Is(err, account.ErrAccountNotFound):
				_ = httpx.JSONEncode(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			case errors.Is(err, account.ErrCannotDeleteOwnAccount):
				_ = httpx.JSONEncode(w, http.StatusConflict, map[string]string{"error": err.Error()})
			default:
				log.Error(r.Context(), "delete account: failed to delete account", err)
				_ = httpx.JSONEncode(w, http.StatusInternalServerError, map[string]string{"error": "failed to delete account"})
			}
			return
		}
		log.Info(r.Context(), "account deleted", "account_id", id.String(), "actor_account_id", actorID.String())
		w.WriteHeader(http.StatusNoContent)
	})
}
