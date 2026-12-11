package connector

import (
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lennardclaproth/ta11y/internal/connector"
	"github.com/lennardclaproth/ta11y/internal/logging"
	httpx "github.com/lennardclaproth/ta11y/transport/http"
)

const (
	// maxRegistrationBytes bounds a registration body; real ones are a few hundred bytes.
	maxRegistrationBytes = 64 << 10
	// registrationsPerCaller caps one caller's registrations per registrationWindow. A
	// client registers once per install, so a person stays far below it, and one caller
	// flooding registration no longer locks everyone else out.
	registrationsPerCaller = 10
	// registrationsPerWindow caps registrations server-wide per registrationWindow. It
	// bounds how fast the clients table can grow when callers spread over many addresses.
	registrationsPerWindow = 300
	registrationWindow     = time.Hour
)

// windowLimiter allows up to perKey events per key, and up to total events overall, per
// fixed window. Keys are only tracked for events within the total, so memory stays bounded.
type windowLimiter struct {
	mu      sync.Mutex
	perKey  int
	total   int
	window  time.Duration
	start   time.Time
	counts  map[string]int
	count   int
	nowFunc func() time.Time
}

func newWindowLimiter(perKey, total int, window time.Duration) *windowLimiter {
	return &windowLimiter{perKey: perKey, total: total, window: window, counts: map[string]int{}, nowFunc: time.Now}
}

// Which limit refused an event.
const (
	limitTotal  = "total"
	limitPerKey = "per_caller"
)

// allow records an event for key and reports whether it is within both limits, and
// otherwise how long until the window resets and which limit refused it.
func (l *windowLimiter) allow(key string) (bool, time.Duration, string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.nowFunc()
	if now.Sub(l.start) >= l.window {
		l.start = now
		l.count = 0
		clear(l.counts)
	}
	if l.count >= l.total {
		return false, l.window - now.Sub(l.start), limitTotal
	}
	if l.counts[key] >= l.perKey {
		return false, l.window - now.Sub(l.start), limitPerKey
	}
	l.count++
	l.counts[key]++
	return true, 0, ""
}

// maxCallerKeyLen bounds a limiter key; an address is far shorter.
const maxCallerKeyLen = 64

// callerKey identifies who is registering. With no trusted proxy it is the connection's
// own address. Behind trustedHops proxies it is the X-Forwarded-For entry the outermost
// one appended -- the trustedHops-th from the right -- because entries left of it are
// whatever the caller sent. A header too short for the configured hops falls back to the
// connection's address.
func callerKey(r *http.Request, trustedHops int) string {
	key := ""
	if trustedHops > 0 {
		var entries []string
		for _, value := range r.Header.Values("X-Forwarded-For") {
			for _, entry := range strings.Split(value, ",") {
				entries = append(entries, strings.TrimSpace(entry))
			}
		}
		if len(entries) >= trustedHops {
			key = entries[len(entries)-trustedHops]
		}
	}
	if key == "" {
		key = r.RemoteAddr
		if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
			key = host
		}
	}
	if len(key) > maxCallerKeyLen {
		key = key[:maxCallerKeyLen]
	}
	return key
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
func RegisterClient(log logging.Logger, commands *connector.Commands, trustedProxyHops int) http.Handler {
	limiter := newWindowLimiter(registrationsPerCaller, registrationsPerWindow, registrationWindow)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The caller's address is only a limiter key: it is personal data, so it is never logged.
		if ok, retryAfter, limit := limiter.allow(callerKey(r, trustedProxyHops)); !ok {
			log.Warn(r.Context(), "connector client registration rate limit reached", "limit", limit)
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
