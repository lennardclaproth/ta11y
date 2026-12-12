// Package mcp serves ta11y's remote MCP server: the tools an AI client uses to read and
// tag one account's cashflow and to read its investment portfolio. Tools are thin, like
// HTTP handlers -- they map arguments onto feature Commands and Queries, and the account
// always comes from the bearer token, never from tool input.
package mcp

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/auth"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lennardclaproth/ta11y/internal/cashflow"
	"github.com/lennardclaproth/ta11y/internal/connector"
	"github.com/lennardclaproth/ta11y/internal/logging"
	"github.com/lennardclaproth/ta11y/internal/portfolio"
)

// accessKey is where the verified connector access sits in TokenInfo.Extra.
const accessKey = "ta11y.access"

// serverInstructions are sent to the client on initialize. They steer the model toward
// the workflow the connector exists for.
const serverInstructions = `ta11y is a personal finance ledger. These tools act on the signed-in person's cashflow transactions and read their investment portfolio.

Typical job: tag the untagged transactions. Call list_tags first and reuse an existing tag whenever one fits -- consistent tags are what make the analytics useful. Create a new tag only when nothing existing fits, and keep it short and in the same style as the existing ones. Then call search_transactions with untagged=true to page through what needs tagging, and tag in batches with tag_transactions (by id) or tag_transactions_by_filter (for many rows sharing a description).

Cashflow amounts are in euro. Tags you set apply immediately and are recorded as set by this connector, so the person can review them in ta11y.

For the investment portfolio, start with get_portfolio_overview or list_positions; get_position_return takes a position_id from list_positions. A position marked unlinked (no listing) or unpriced (no daily figures yet, e.g. opened today) counts with its cost basis only and is left out of portfolio value and return. Portfolio amounts are not converted between currencies: a position's figures are in its listing's currency, which list_positions gives, and portfolio totals add positions up as they are.`

// Deps are the feature use cases the tools call.
type Deps struct {
	Connector        *connector.Queries
	ConnectorUse     *connector.Commands
	CashflowQueries  *cashflow.Queries
	CashflowCommands *cashflow.Commands
	// PortfolioQueries backs the portfolio tools; without it they are not offered.
	PortfolioQueries *portfolio.Queries
}

// NewHandler returns the MCP endpoint: a stateless streamable-HTTP MCP server behind
// bearer-token authentication. A request without a valid token is answered 401 with a
// WWW-Authenticate header pointing at resourceMetadataURL, which is how clients discover
// the authorization server.
//
// Stateless mode serves every request with a temporary session and never issues an
// Mcp-Session-Id, so it works on any instance behind a load balancer. The SDK accepts
// both the 2026-07-28 protocol (which requires stateless servers) and older protocol
// versions in this mode: for those it synthesises the initialized session state per
// request, so a client's initialize handshake and later calls still succeed. GET (the
// standalone SSE stream) answers 405, which older clients treat as "no server push".
func NewHandler(log logging.Logger, deps Deps, version, resourceMetadataURL string) http.Handler {
	server := sdk.NewServer(&sdk.Implementation{
		Name:    "ta11y",
		Title:   "ta11y cashflow and portfolio",
		Version: version,
	}, &sdk.ServerOptions{Instructions: serverInstructions})

	registerReadTools(server, log, deps)
	if deps.PortfolioQueries != nil {
		registerPortfolioTools(server, log, deps)
	}
	registerWriteTools(server, log, deps)

	streamable := sdk.NewStreamableHTTPHandler(
		func(*http.Request) *sdk.Server { return server },
		&sdk.StreamableHTTPOptions{
			Stateless: true,
			// The SDK's DNS-rebinding guard refuses a non-localhost Host on a loopback
			// connection, which breaks a tunnel or reverse proxy on the same host. It
			// protects servers that trust the network; this one demands a bearer token on
			// every request and reads no cookie, so a rebound page gains nothing.
			DisableLocalhostProtection: true,
		},
	)
	return auth.RequireBearerToken(verifier(log, deps.Connector, deps.ConnectorUse), &auth.RequireBearerTokenOptions{
		ResourceMetadataURL: resourceMetadataURL,
	})(streamable)
}

// verifier resolves a bearer token through the connector feature, which also re-checks
// the sign-in allowlist on every request, and records the grant's use.
func verifier(log logging.Logger, queries *connector.Queries, commands *connector.Commands) auth.TokenVerifier {
	return func(ctx context.Context, token string, _ *http.Request) (*auth.TokenInfo, error) {
		access, err := queries.ResolveAccessToken(ctx, token)
		if err != nil {
			if errors.Is(err, connector.ErrTokenInvalid) {
				return nil, fmt.Errorf("%w: %w", auth.ErrInvalidToken, err)
			}
			log.Error(ctx, "mcp: failed to verify access token", err)
			return nil, errors.New("failed to verify access token")
		}
		commands.RecordUse(ctx, access)
		return &auth.TokenInfo{
			Scopes:     access.Scopes.Strings(),
			Expiration: access.ExpiresAt,
			UserID:     access.AccountID.String(),
			Extra:      map[string]any{accessKey: access},
		}, nil
	}
}

// errNoAccess is returned when a tool call somehow arrives without a verified token.
var errNoAccess = errors.New("not authenticated")

// errWriteScope is the tool error a read-only connection gets from a write tool.
var errWriteScope = errors.New("this connection was granted read access only; reconnect ta11y with write access to change transactions")

// accessFrom returns the verified access of the request's bearer token.
func accessFrom(req *sdk.CallToolRequest) (*connector.Access, error) {
	if req == nil || req.Extra == nil || req.Extra.TokenInfo == nil {
		return nil, errNoAccess
	}
	access, ok := req.Extra.TokenInfo.Extra[accessKey].(*connector.Access)
	if !ok || access == nil {
		return nil, errNoAccess
	}
	return access, nil
}

// requireScope returns the access when it carries scope.
func requireScope(req *sdk.CallToolRequest, scope connector.Scope) (*connector.Access, error) {
	access, err := accessFrom(req)
	if err != nil {
		return nil, err
	}
	if !access.Scopes.Has(scope) {
		if scope == connector.ScopeWrite {
			return nil, errWriteScope
		}
		return nil, fmt.Errorf("this connection lacks the %s scope", scope)
	}
	return access, nil
}
