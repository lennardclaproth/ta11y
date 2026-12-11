package connector

import (
	"encoding/json"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/lennardclaproth/ta11y/internal/connector"
	"github.com/lennardclaproth/ta11y/internal/logging"
	httpx "github.com/lennardclaproth/ta11y/transport/http"
)

const (
	// maxRegistrationBytes bounds a registration body; real ones are a few hundred bytes.
	maxRegistrationBytes = 64 << 10
	// registrationsPerWindow caps registrations server-wide per registrationWindow. A
	// client registers once per install, so a handful of people stay far below it, while
	// a flood of bogus registrations is cut off. It is global rather than per address:
	// behind Cloud Run's front end the remote address is not the caller's, and
	// X-Forwarded-For is whatever the caller says.
	registrationsPerWindow = 60
	registrationWindow     = time.Hour
)

// windowLimiter allows up to limit events per fixed window.
type windowLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	start   time.Time
	count   int
	nowFunc func() time.Time
}

func newWindowLimiter(limit int, window time.Duration) *windowLimiter {
	return &windowLimiter{limit: limit, window: window, nowFunc: time.Now}
}

// allow records an event and reports whether it is within the limit, and otherwise how
// long until the window resets.
func (l *windowLimiter) allow() (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.nowFunc()
	if now.Sub(l.start) >= l.window {
		l.start = now
		l.count = 0
	}
	if l.count >= l.limit {
		return false, l.window - now.Sub(l.start)
	}
	l.count++
	return true, 0
}

// RegisterClientRequest is a dynamic client registration request (RFC 7591). Clients
// send many more metadata fields (logo_uri, client_uri, software_id, ...); they are
// accepted and ignored rather than refused, which is what RFC 7591 asks of a server.
type RegisterClientRequest struct {
	ClientName              string   `json:"client_name"`
	RedirectURIs            []string `json:"redirect_uris"`
	GrantTypes              []string `json:"grant_types"`
	ResponseTypes           []string `json:"response_types"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
}

// RegisterClientResponse is the registered client (RFC 7591 §3.2.1). There is no
// client secret: every client is public and proves itself with PKCE.
type RegisterClientResponse struct {
	ClientID                string   `json:"client_id"`
	ClientIDIssuedAt        int64    `json:"client_id_issued_at"`
	ClientName              string   `json:"client_name"`
	RedirectURIs            []string `json:"redirect_uris"`
	GrantTypes              []string `json:"grant_types"`
	ResponseTypes           []string `json:"response_types"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
}

// RegisterClient registers an MCP client dynamically.
//
// @Summary     Register an OAuth client
// @Description Dynamic client registration (RFC 7591) for public MCP clients. Redirect URIs must be https, or http on a loopback address.
// @Tags        connector
// @Accept      application/json
// @Produce     application/json
// @Param       payload body RegisterClientRequest true "Client metadata"
// @Success     201 {object} RegisterClientResponse
// @Failure     400 {object} OAuthErrorResponse
// @Failure     429 {object} OAuthErrorResponse
// @Router      /oauth/register [post]
func RegisterClient(log logging.Logger, commands *connector.Commands) http.Handler {
	limiter := newWindowLimiter(registrationsPerWindow, registrationWindow)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ok, retryAfter := limiter.allow(); !ok {
			log.Warn(r.Context(), "connector client registration rate limit reached")
			w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter.Seconds())+1))
			_ = httpx.JSONEncode(w, http.StatusTooManyRequests, OAuthErrorResponse{
				Error:            "temporarily_unavailable",
				ErrorDescription: "too many client registrations; try again later",
			})
			return
		}

		var req RegisterClientRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRegistrationBytes)).Decode(&req); err != nil {
			_ = httpx.JSONEncode(w, http.StatusBadRequest, OAuthErrorResponse{
				Error:            connector.ErrInvalidClientMetadata.Error(),
				ErrorDescription: "the registration body is not valid JSON",
			})
			return
		}

		client, err := commands.RegisterClient(r.Context(), connector.ClientRegistration{
			Name:                    req.ClientName,
			RedirectURIs:            req.RedirectURIs,
			GrantTypes:              req.GrantTypes,
			ResponseTypes:           req.ResponseTypes,
			TokenEndpointAuthMethod: req.TokenEndpointAuthMethod,
		})
		if err != nil {
			writeOAuthError(w, r, log, "register client", err)
			return
		}

		log.Info(r.Context(), "connector client registered", "client_id", client.ID.String())
		w.Header().Set("Cache-Control", "no-store")
		_ = httpx.JSONEncode(w, http.StatusCreated, RegisterClientResponse{
			ClientID:                client.ID.String(),
			ClientIDIssuedAt:        client.CreatedAt.Unix(),
			ClientName:              client.Name,
			RedirectURIs:            client.RedirectURIs,
			GrantTypes:              connector.SupportedGrantTypes,
			ResponseTypes:           []string{"code"},
			TokenEndpointAuthMethod: connector.TokenEndpointAuthNone,
		})
	})
}
