package connector

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/lennardclaproth/ta11y/internal/connector"
	"github.com/lennardclaproth/ta11y/internal/logging"
	httpx "github.com/lennardclaproth/ta11y/transport/http"
)

// ConsentPath is the web app page that shows the consent screen.
const ConsentPath = "/connect"

// AuthorizationRequestParams are the authorization request's parameters, as they arrive
// on /oauth/authorize and as the consent screen sends them back.
type AuthorizationRequestParams struct {
	ResponseType        string `query:"response_type" json:"response_type"`
	ClientID            string `query:"client_id" json:"client_id"`
	RedirectURI         string `query:"redirect_uri" json:"redirect_uri"`
	Scope               string `query:"scope" json:"scope"`
	State               string `query:"state" json:"state"`
	CodeChallenge       string `query:"code_challenge" json:"code_challenge"`
	CodeChallengeMethod string `query:"code_challenge_method" json:"code_challenge_method"`
	Resource            string `query:"resource" json:"resource"`
}

func (p AuthorizationRequestParams) toFeature() connector.AuthorizationParams {
	return connector.AuthorizationParams{
		ResponseType:        p.ResponseType,
		ClientID:            p.ClientID,
		RedirectURI:         p.RedirectURI,
		Scope:               p.Scope,
		State:               p.State,
		CodeChallenge:       p.CodeChallenge,
		CodeChallengeMethod: p.CodeChallengeMethod,
		Resource:            p.Resource,
	}
}

// Authorize is the OAuth authorization endpoint. It validates the request and sends the
// browser to the web app's consent screen with the same parameters; the consent screen
// takes care of signing in first. An unknown client or unregistered redirect URI is shown
// as an error and never redirected, so this cannot be used as an open redirector; any
// other problem is reported back to the client's redirect URI.
//
// @Summary     OAuth authorization endpoint
// @Description Authorization code + PKCE (S256). Browser-facing: redirects to the consent screen, or back to the client with an error.
// @Tags        connector
// @Param       response_type query string true "Must be code"
// @Param       client_id query string true "Registered client id"
// @Param       redirect_uri query string false "Registered redirect URI"
// @Param       scope query string false "Space-separated: read, write"
// @Param       state query string false "Opaque client state"
// @Param       code_challenge query string true "PKCE challenge"
// @Param       code_challenge_method query string true "Must be S256"
// @Param       resource query string false "The MCP endpoint (RFC 8707)"
// @Success     302 {string} string "Redirect to the consent screen or back to the client"
// @Failure     400 {string} string "Unknown client or redirect URI"
// @Router      /oauth/authorize [get]
func Authorize(log logging.Logger, queries *connector.Queries, endpoints Endpoints, frontendURL string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		params, err := httpx.DecodeQuery[AuthorizationRequestParams](r)
		if err != nil {
			http.Error(w, "invalid authorization request", http.StatusBadRequest)
			return
		}

		req, err := queries.ValidateAuthorization(r.Context(), params.toFeature())
		if err != nil {
			if req == nil {
				body, _, ok := toOAuthError(err)
				if !ok {
					log.Error(r.Context(), "authorize: failed to validate request", err)
					http.Error(w, "authorization failed", http.StatusInternalServerError)
					return
				}
				http.Error(w, "This connection request cannot be completed: "+body.ErrorDescription, http.StatusBadRequest)
				return
			}
			body, _, _ := toOAuthError(err)
			http.Redirect(w, r, clientRedirect(req, endpoints, map[string]string{ //nolint:gosec // req carries only a redirect URI the client registered; ValidateAuthorization returns no request otherwise
				"error":             body.Error,
				"error_description": body.ErrorDescription,
			}), http.StatusFound)
			return
		}

		target, err := url.Parse(strings.TrimRight(frontendURL, "/") + ConsentPath)
		if err != nil {
			log.Error(r.Context(), "authorize: invalid frontend URL", err)
			http.Error(w, "authorization failed", http.StatusInternalServerError)
			return
		}
		target.RawQuery = r.URL.RawQuery
		http.Redirect(w, r, target.String(), http.StatusFound)
	})
}

// ConsentDetailsResponse is what the consent screen shows about a request.
type ConsentDetailsResponse struct {
	ClientID   string `json:"client_id"`
	ClientName string `json:"client_name"`
	// RedirectHost is where the person will be sent, so a look-alike name with an
	// unfamiliar destination can be spotted.
	RedirectHost string   `json:"redirect_host"`
	Scopes       []string `json:"scopes"`
}

// ConsentDetails validates an authorization request for the signed-in person and returns
// what the consent screen shows. A client shown to a person is kept from then on, so
// denying or abandoning the connection does not get its registration swept.
//
// @Summary     Describe a connection request
// @Description Validates an authorization request and returns the client and scopes for the consent screen.
// @Tags        connector
// @Produce     application/json
// @Param       client_id query string true "Registered client id"
// @Param       redirect_uri query string false "Registered redirect URI"
// @Param       scope query string false "Space-separated: read, write"
// @Success     200 {object} ConsentDetailsResponse
// @Failure     400 {object} OAuthErrorResponse
// @Failure     401 {object} map[string]string
// @Router      /oauth/consent [get]
func ConsentDetails(log logging.Logger, queries *connector.Queries, commands *connector.Commands) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := httpx.AccountID(w, r); !ok {
			return
		}
		params, err := httpx.DecodeQuery[AuthorizationRequestParams](r)
		if err != nil {
			_ = httpx.JSONEncode(w, http.StatusBadRequest, OAuthErrorResponse{Error: "invalid_request"})
			return
		}
		req, err := queries.ValidateAuthorization(r.Context(), params.toFeature())
		if err != nil {
			writeConsentError(w, r, log, "consent details", err)
			return
		}
		commands.MarkPresented(r.Context(), req.Client.ID)
		_ = httpx.JSONEncode(w, http.StatusOK, ConsentDetailsResponse{
			ClientID:     req.Client.ID.String(),
			ClientName:   req.Client.Name,
			RedirectHost: redirectHost(req.RedirectURI),
			Scopes:       req.Scopes.Strings(),
		})
	})
}

// ConsentDecisionRequest is the person's answer on the consent screen, with the
// authorization request it answers.
type ConsentDecisionRequest struct {
	AuthorizationRequestParams
	Approve bool `json:"approve"`
}

// ConsentDecisionResponse is where the browser goes next: back to the client with a code
// or with access_denied.
type ConsentDecisionResponse struct {
	RedirectTo string `json:"redirect_to"`
}

// ConsentDecision records the person's Allow or Deny. It is cookie-authenticated and
// state-changing, so it sits behind the session and the origin check like every other
// protected mutation; the request is validated again rather than trusted from the page.
//
// @Summary     Allow or deny a connection request
// @Description Issues an authorization code on Allow; returns the URL to send the browser to either way.
// @Tags        connector
// @Accept      application/json
// @Produce     application/json
// @Param       payload body ConsentDecisionRequest true "Decision and the authorization request"
// @Success     200 {object} ConsentDecisionResponse
// @Failure     400 {object} OAuthErrorResponse
// @Failure     401 {object} map[string]string
// @Failure     500 {object} OAuthErrorResponse
// @Router      /oauth/consent [post]
func ConsentDecision(log logging.Logger, queries *connector.Queries, commands *connector.Commands, endpoints Endpoints) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		accountID, ok := httpx.AccountID(w, r)
		if !ok {
			return
		}
		decision, err := httpx.JSONDecode[ConsentDecisionRequest](r)
		if err != nil {
			if httpx.WriteDecodeError(w, err) {
				return
			}
			_ = httpx.JSONEncode(w, http.StatusBadRequest, OAuthErrorResponse{Error: "invalid_request"})
			return
		}

		req, err := queries.ValidateAuthorization(r.Context(), decision.toFeature())
		if err != nil {
			if req == nil {
				writeConsentError(w, r, log, "consent decision", err)
				return
			}
			body, _, _ := toOAuthError(err)
			_ = httpx.JSONEncode(w, http.StatusOK, ConsentDecisionResponse{RedirectTo: clientRedirect(req, endpoints, map[string]string{
				"error":             body.Error,
				"error_description": body.ErrorDescription,
			})})
			return
		}

		if !decision.Approve {
			log.Info(r.Context(), "connector consent denied", "client_id", req.Client.ID.String())
			_ = httpx.JSONEncode(w, http.StatusOK, ConsentDecisionResponse{RedirectTo: clientRedirect(req, endpoints, map[string]string{
				"error":             "access_denied",
				"error_description": "the person declined the connection",
			})})
			return
		}

		code, err := commands.Approve(r.Context(), accountID, req)
		if err != nil {
			writeConsentError(w, r, log, "consent decision", err)
			return
		}
		log.Info(r.Context(), "connector consent granted",
			"client_id", req.Client.ID.String(), "account_id", accountID.String(), "scopes", req.Scopes.String())
		_ = httpx.JSONEncode(w, http.StatusOK, ConsentDecisionResponse{
			RedirectTo: clientRedirect(req, endpoints, map[string]string{"code": code}),
		})
	})
}

// clientRedirect builds the redirect back to the client, carrying state and the issuer
// (RFC 9207) alongside the given parameters.
func clientRedirect(req *connector.AuthorizationRequest, endpoints Endpoints, params map[string]string) string {
	target, err := url.Parse(req.RedirectURI)
	if err != nil {
		return req.RedirectURI
	}
	query := target.Query()
	for key, value := range params {
		if value != "" {
			query.Set(key, value)
		}
	}
	if req.State != "" {
		query.Set("state", req.State)
	}
	query.Set("iss", endpoints.Issuer)
	target.RawQuery = query.Encode()
	return target.String()
}

func redirectHost(redirectURI string) string {
	parsed, err := url.Parse(redirectURI)
	if err != nil {
		return ""
	}
	return parsed.Host
}
