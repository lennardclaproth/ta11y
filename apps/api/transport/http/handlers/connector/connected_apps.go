package connector

import (
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/lennardclaproth/ta11y/internal/connector"
	"github.com/lennardclaproth/ta11y/internal/logging"
	httpx "github.com/lennardclaproth/ta11y/transport/http"
)

// ConnectedAppResponse is one connected client.
type ConnectedAppResponse struct {
	ID         uuid.UUID  `json:"id"`
	ClientID   uuid.UUID  `json:"client_id"`
	ClientName string     `json:"client_name"`
	Scopes     []string   `json:"scopes"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

// ConnectedAppsResponse lists the account's connected clients.
type ConnectedAppsResponse struct {
	Data []ConnectedAppResponse `json:"data"`
}

// GetConnectedApps lists the clients the signed-in account has connected.
//
// @Summary     List connected apps
// @Description The AI clients connected to the signed-in account over MCP, with their scopes.
// @Tags        connector
// @Produce     application/json
// @Success     200 {object} ConnectedAppsResponse
// @Failure     401 {object} map[string]string
// @Failure     500 {object} map[string]string
// @Router      /connected-apps [get]
func GetConnectedApps(log logging.Logger, queries *connector.Queries) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		accountID, ok := httpx.AccountID(w, r)
		if !ok {
			return
		}
		apps, err := queries.ConnectedApps(r.Context(), accountID)
		if err != nil {
			log.Error(r.Context(), "connected apps: failed to list", err)
			_ = httpx.JSONEncode(w, http.StatusInternalServerError, map[string]string{"error": "failed to list connected apps"})
			return
		}
		out := make([]ConnectedAppResponse, 0, len(apps))
		for _, app := range apps {
			out = append(out, ConnectedAppResponse{
				ID:         app.GrantID,
				ClientID:   app.ClientID,
				ClientName: app.ClientName,
				Scopes:     app.Scopes.Strings(),
				CreatedAt:  app.CreatedAt,
				LastUsedAt: app.LastUsedAt,
			})
		}
		_ = httpx.JSONEncode(w, http.StatusOK, ConnectedAppsResponse{Data: out})
	})
}

// RevokeConnectedApp disconnects a client: its access and refresh tokens stop working
// immediately.
//
// @Summary     Revoke a connected app
// @Description Disconnects the client and revokes every token issued to it.
// @Tags        connector
// @Param       app_id path string true "Connected app id"
// @Success     204 {string} string "Revoked"
// @Failure     400 {object} map[string]string
// @Failure     401 {object} map[string]string
// @Failure     404 {object} map[string]string
// @Failure     500 {object} map[string]string
// @Router      /connected-apps/{app_id} [delete]
func RevokeConnectedApp(log logging.Logger, commands *connector.Commands) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		accountID, ok := httpx.AccountID(w, r)
		if !ok {
			return
		}
		grantID, err := uuid.Parse(r.PathValue("app_id"))
		if err != nil {
			_ = httpx.JSONEncode(w, http.StatusBadRequest, map[string]string{"app_id": "app_id must be a valid UUID"})
			return
		}
		if err := commands.RevokeGrant(r.Context(), accountID, grantID); err != nil {
			if errors.Is(err, connector.ErrGrantNotFound) {
				_ = httpx.JSONEncode(w, http.StatusNotFound, map[string]string{"error": err.Error()})
				return
			}
			log.Error(r.Context(), "connected apps: failed to revoke", err)
			_ = httpx.JSONEncode(w, http.StatusInternalServerError, map[string]string{"error": "failed to revoke connected app"})
			return
		}
		log.Info(r.Context(), "connected app revoked", "account_id", accountID.String(), "grant_id", grantID.String())
		w.WriteHeader(http.StatusNoContent)
	})
}
