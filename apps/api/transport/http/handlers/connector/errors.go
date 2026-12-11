package connector

import (
	"errors"
	"net/http"
	"strings"

	"github.com/lennardclaproth/ta11y/internal/connector"
	"github.com/lennardclaproth/ta11y/internal/logging"
	httpx "github.com/lennardclaproth/ta11y/transport/http"
)

// OAuthErrorResponse is the error body OAuth endpoints answer with (RFC 6749 §5.2).
type OAuthErrorResponse struct {
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description,omitempty"`
}

// oauthErrors pairs each feature error with the HTTP status it is answered with.
var oauthErrors = []struct {
	err    error
	status int
}{
	{connector.ErrInvalidRequest, http.StatusBadRequest},
	{connector.ErrInvalidClient, http.StatusUnauthorized},
	{connector.ErrInvalidGrant, http.StatusBadRequest},
	{connector.ErrInvalidScope, http.StatusBadRequest},
	{connector.ErrInvalidTarget, http.StatusBadRequest},
	{connector.ErrUnsupportedGrantType, http.StatusBadRequest},
	{connector.ErrUnsupportedResponseType, http.StatusBadRequest},
	{connector.ErrInvalidRedirectURI, http.StatusBadRequest},
	{connector.ErrInvalidClientMetadata, http.StatusBadRequest},
}

// toOAuthError maps a feature error to its OAuth error code, description and status.
// The error code is the sentinel's own text; the description is what was wrapped
// around it. ok is false for an unexpected error.
func toOAuthError(err error) (body OAuthErrorResponse, status int, ok bool) {
	for _, known := range oauthErrors {
		if errors.Is(err, known.err) {
			code := known.err.Error()
			description := strings.TrimPrefix(strings.TrimPrefix(err.Error(), code), ": ")
			return OAuthErrorResponse{Error: code, ErrorDescription: description}, known.status, true
		}
	}
	return OAuthErrorResponse{Error: "server_error"}, http.StatusInternalServerError, false
}

// writeOAuthError answers with an OAuth error body, logging anything unexpected.
func writeOAuthError(w http.ResponseWriter, r *http.Request, log logging.Logger, operation string, err error) {
	body, status, ok := toOAuthError(err)
	if !ok {
		log.Error(r.Context(), operation+": unexpected failure", err)
	}
	w.Header().Set("Cache-Control", "no-store")
	_ = httpx.JSONEncode(w, status, body)
}

// writeConsentError is writeOAuthError for the consent endpoints. They authenticate with
// the session cookie, where 401 means "signed out" and sends the web app to sign in, so an
// unknown client is a plain 400 there. 401 stays for the token and revocation endpoints,
// where RFC 6749 asks for it.
func writeConsentError(w http.ResponseWriter, r *http.Request, log logging.Logger, operation string, err error) {
	body, status, ok := toOAuthError(err)
	if !ok {
		log.Error(r.Context(), operation+": unexpected failure", err)
	}
	if status == http.StatusUnauthorized {
		status = http.StatusBadRequest
	}
	w.Header().Set("Cache-Control", "no-store")
	_ = httpx.JSONEncode(w, status, body)
}
