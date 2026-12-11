package connector

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/lennardclaproth/ta11y/internal/account"
	"github.com/lennardclaproth/ta11y/internal/auth"
	"github.com/lennardclaproth/ta11y/internal/logging"
)

// QueryStore reads clients, grants and tokens.
type QueryStore interface {
	// GetClient returns the client, or nil when there is none with that id.
	GetClient(ctx context.Context, id uuid.UUID) (*Client, error)
	// GetTokenGrant returns the token with that hash and its grant, or nil when none.
	GetTokenGrant(ctx context.Context, tokenHash string) (*TokenGrant, error)
	// ListConnectedApps returns the account's live grants, most recently created first.
	ListConnectedApps(ctx context.Context, accountID uuid.UUID) ([]ConnectedApp, error)
	// TouchGrant records that a grant was used.
	TouchGrant(ctx context.Context, id uuid.UUID, at time.Time) error
}

// admission is the sign-in policy applied to connector tokens: the account must still
// exist and its email must still be on the allowlist, exactly as for sessions.
type admission struct {
	accounts   *account.Queries
	allowEmail auth.EmailAllowFunc
}

func newAdmission(accounts *account.Queries, allowEmail auth.EmailAllowFunc) admission {
	if allowEmail == nil {
		allowEmail = func(string) bool { return true }
	}
	return admission{accounts: accounts, allowEmail: allowEmail}
}

// admits reports whether the account may still be acted for.
func (a admission) admits(ctx context.Context, accountID uuid.UUID) (bool, error) {
	acc, err := a.accounts.GetByID(ctx, accountID)
	if err != nil {
		if errors.Is(err, account.ErrAccountNotFound) {
			return false, nil
		}
		return false, fmt.Errorf("connector: load account: %w", err)
	}
	email := ""
	if acc.Email != nil {
		email = *acc.Email
	}
	return a.allowEmail(auth.NormalizeEmail(email)), nil
}

// Queries exposes connector read-side use cases.
type Queries struct {
	qs       QueryStore
	admit    admission
	resource string
	log      logging.Logger
}

// NewQueries creates connector read-side use cases. resource is the MCP endpoint's URL,
// the only audience tokens are issued for; allowEmail is the sign-in allowlist.
func NewQueries(qs QueryStore, accounts *account.Queries, allowEmail auth.EmailAllowFunc, resource string, log logging.Logger) *Queries {
	return &Queries{qs: qs, admit: newAdmission(accounts, allowEmail), resource: resource, log: log}
}

// Resource returns the MCP endpoint's URL.
func (q *Queries) Resource() string { return q.resource }

// Client returns a registered client by its client_id, or ErrInvalidClient.
func (q *Queries) Client(ctx context.Context, clientID string) (*Client, error) {
	return lookupClient(ctx, q.qs, clientID)
}

func lookupClient(ctx context.Context, qs QueryStore, clientID string) (*Client, error) {
	id, err := uuid.Parse(strings.TrimSpace(clientID))
	if err != nil {
		return nil, fmt.Errorf("%w: unknown client_id", ErrInvalidClient)
	}
	client, err := qs.GetClient(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("connector: load client: %w", err)
	}
	if client == nil {
		return nil, fmt.Errorf("%w: unknown client_id", ErrInvalidClient)
	}
	return client, nil
}

// ValidateAuthorization checks an authorization request.
//
// The error comes in two kinds, told apart by the returned request. When the client or
// its redirect URI cannot be trusted the request is nil and the error must be shown to
// the person, never redirected -- otherwise this server would be an open redirector.
// When those check out but something else is wrong, the request is returned with its
// RedirectURI and State set so the error can be sent back to the client.
func (q *Queries) ValidateAuthorization(ctx context.Context, params AuthorizationParams) (*AuthorizationRequest, error) {
	client, err := q.Client(ctx, params.ClientID)
	if err != nil {
		return nil, err
	}
	redirectURI, err := validateRedirectTarget(client, params.RedirectURI)
	if err != nil {
		return nil, err
	}

	req := &AuthorizationRequest{Client: client, RedirectURI: redirectURI, RequestedRedirectURI: params.RedirectURI, State: params.State}
	scopes, err := validateRequest(params, q.resource)
	if err != nil {
		return req, err
	}
	req.Scopes = scopes
	req.CodeChallenge = params.CodeChallenge
	req.Resource = params.Resource
	return req, nil
}

// ResolveAccessToken turns a presented access token into the access it grants. Every
// failure -- unknown, expired, revoked, revoked grant, an account no longer on the
// allowlist -- is ErrTokenInvalid, so a client is told only to authorise again.
// Re-checking the allowlist here is what makes removing someone take effect at once.
func (q *Queries) ResolveAccessToken(ctx context.Context, raw string) (*Access, error) {
	if raw == "" {
		return nil, ErrTokenInvalid
	}
	found, err := q.qs.GetTokenGrant(ctx, auth.HashToken(raw))
	if err != nil {
		return nil, fmt.Errorf("connector: resolve access token: %w", err)
	}
	now := time.Now().UTC()
	if found == nil || found.Token.Kind != TokenKindAccess || !found.Token.Active(now) || found.Grant.RevokedAt != nil {
		return nil, ErrTokenInvalid
	}

	admitted, err := q.admit.admits(ctx, found.Grant.AccountID)
	if err != nil {
		return nil, err
	}
	if !admitted {
		return nil, ErrTokenInvalid
	}

	// Last use is shown on Connected apps and nothing else depends on it, so failing to
	// record it must not refuse the request.
	if found.Grant.LastUsedAt == nil || now.Sub(*found.Grant.LastUsedAt) > grantTouchInterval {
		if err := q.qs.TouchGrant(ctx, found.Grant.ID, now); err != nil {
			q.log.Warn(ctx, "connector: failed recording grant use", "grant_id", found.Grant.ID.String(), "error", err.Error())
		}
	}

	return &Access{
		AccountID:  found.Grant.AccountID,
		GrantID:    found.Grant.ID,
		ClientID:   found.Grant.ClientID,
		ClientName: found.ClientName,
		Scopes:     storedScopes(found.Token.Scopes).Intersect(storedScopes(found.Grant.Scopes)),
		ExpiresAt:  found.Token.ExpiresAt,
	}, nil
}

// ConnectedApps lists the clients the account has connected and not revoked.
func (q *Queries) ConnectedApps(ctx context.Context, accountID uuid.UUID) ([]ConnectedApp, error) {
	apps, err := q.qs.ListConnectedApps(ctx, accountID)
	if err != nil {
		return nil, fmt.Errorf("connector: list connected apps: %w", err)
	}
	return apps, nil
}
