package connector

import (
	"fmt"
	"net/http"

	"github.com/lennardclaproth/ta11y/internal/connector"
	"github.com/lennardclaproth/ta11y/internal/logging"
	httpx "github.com/lennardclaproth/ta11y/transport/http"
)

// maxFormBytes bounds a token or revocation request body.
const maxFormBytes = 16 << 10

// TokenResponse is a successful token response (RFC 6749 §5.1).
type TokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
}

// Token is the OAuth token endpoint: it redeems authorization codes (with the PKCE
// verifier) and rotates refresh tokens. Clients are public, so client_id comes from the
// form, or from HTTP Basic for clients that send it that way.
//
// @Summary     OAuth token endpoint
// @Description grant_type authorization_code (with code_verifier) or refresh_token. Refresh tokens rotate.
// @Tags        connector
// @Accept      application/x-www-form-urlencoded
// @Produce     application/json
// @Param       grant_type formData string true "authorization_code or refresh_token"
// @Param       client_id formData string true "Registered client id"
// @Param       code formData string false "Authorization code"
// @Param       code_verifier formData string false "PKCE verifier"
// @Param       redirect_uri formData string false "Redirect URI used for the code"
// @Param       refresh_token formData string false "Refresh token"
// @Param       scope formData string false "Narrower scope on refresh"
// @Param       resource formData string false "The MCP endpoint (RFC 8707)"
// @Success     200 {object} TokenResponse
// @Failure     400 {object} OAuthErrorResponse
// @Failure     401 {object} OAuthErrorResponse
// @Router      /oauth/token [post]
func Token(log logging.Logger, commands *connector.Commands) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := parseForm(w, r); err != nil {
			writeOAuthError(w, r, log, "token", err)
			return
		}
		clientID := formClientID(r)

		var (
			issued *connector.IssuedTokens
			err    error
		)
		switch grantType := r.PostForm.Get("grant_type"); grantType {
		case "authorization_code":
			issued, err = commands.ExchangeCode(r.Context(), connector.CodeExchange{
				Code:         r.PostForm.Get("code"),
				ClientID:     clientID,
				RedirectURI:  r.PostForm.Get("redirect_uri"),
				CodeVerifier: r.PostForm.Get("code_verifier"),
				Resource:     r.PostForm.Get("resource"),
			})
		case "refresh_token":
			issued, err = commands.Refresh(r.Context(), connector.RefreshExchange{
				RefreshToken: r.PostForm.Get("refresh_token"),
				ClientID:     clientID,
				Scope:        r.PostForm.Get("scope"),
				Resource:     r.PostForm.Get("resource"),
			})
		case "":
			err = fmt.Errorf("%w: grant_type is required", connector.ErrInvalidRequest)
		default:
			err = fmt.Errorf("%w: %q", connector.ErrUnsupportedGrantType, grantType)
		}
		if err != nil {
			writeOAuthError(w, r, log, "token", err)
			return
		}

		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Pragma", "no-cache")
		_ = httpx.JSONEncode(w, http.StatusOK, TokenResponse{
			AccessToken:  issued.AccessToken,
			TokenType:    "Bearer",
			ExpiresIn:    int64(issued.ExpiresIn.Seconds()),
			RefreshToken: issued.RefreshToken,
			Scope:        issued.Scopes.String(),
		})
	})
}

// Revoke is the token revocation endpoint (RFC 7009). It answers 200 for an unknown
// token, as the RFC requires. Revoking a refresh token disconnects the client.
//
// @Summary     OAuth token revocation
// @Description RFC 7009. Revoking a refresh token disconnects the client; revoking an access token ends that token.
// @Tags        connector
// @Accept      application/x-www-form-urlencoded
// @Param       token formData string true "The token to revoke"
// @Param       client_id formData string true "Registered client id"
// @Success     200 {string} string "Revoked"
// @Failure     400 {object} OAuthErrorResponse
// @Failure     401 {object} OAuthErrorResponse
// @Router      /oauth/revoke [post]
func Revoke(log logging.Logger, commands *connector.Commands) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := parseForm(w, r); err != nil {
			writeOAuthError(w, r, log, "revoke", err)
			return
		}
		if err := commands.RevokeToken(r.Context(), r.PostForm.Get("token"), formClientID(r)); err != nil {
			writeOAuthError(w, r, log, "revoke", err)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
}

func parseForm(w http.ResponseWriter, r *http.Request) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		return fmt.Errorf("%w: the request body must be form-encoded", connector.ErrInvalidRequest)
	}
	return nil
}

func formClientID(r *http.Request) string {
	if id := r.PostForm.Get("client_id"); id != "" {
		return id
	}
	if id, _, ok := r.BasicAuth(); ok {
		return id
	}
	return ""
}
