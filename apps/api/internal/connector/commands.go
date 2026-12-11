package connector

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/lennardclaproth/ta11y/internal/account"
	"github.com/lennardclaproth/ta11y/internal/auth"
	"github.com/lennardclaproth/ta11y/internal/logging"
)

// CommandStore persists clients, codes, grants and tokens.
type CommandStore interface {
	// Do runs fn within a single database transaction.
	Do(ctx context.Context, fn func(txCtx context.Context) error) error
	CreateClient(ctx context.Context, client *Client) error
	CreateCode(ctx context.Context, code *AuthorizationCode) error
	// ConsumeCode marks a code used and returns it, or nil when it is unknown or was
	// already used. Marking and reading are one statement, so a code redeems once.
	ConsumeCode(ctx context.Context, codeHash string, at time.Time) (*AuthorizationCode, error)
	// GetCode returns a code whether or not it was used, or nil when it is unknown.
	GetCode(ctx context.Context, codeHash string) (*AuthorizationCode, error)
	// LinkCodeGrant records the grant a redeemed code produced.
	LinkCodeGrant(ctx context.Context, codeHash string, grantID uuid.UUID) error
	// UpsertGrant records consent for (account, client), replacing the scopes of a live
	// grant that already exists, and returns the live grant's id.
	UpsertGrant(ctx context.Context, grant *Grant) (uuid.UUID, error)
	CreateTokens(ctx context.Context, tokens []*Token) error
	// RevokeToken revokes one token and returns 1, or 0 when it was already revoked.
	RevokeToken(ctx context.Context, id uuid.UUID, at time.Time) (int, error)
	// RevokeGrant revokes a live grant of the account together with every token issued
	// under it and every unredeemed code of its client, returning how many grants it
	// revoked.
	RevokeGrant(ctx context.Context, accountID, grantID uuid.UUID, at time.Time) (int, error)
	// TouchGrant records that a grant was used.
	TouchGrant(ctx context.Context, id uuid.UUID, at time.Time) error
	// MarkClientPresented records when a client was first shown on the consent screen;
	// later calls leave that time alone.
	MarkClientPresented(ctx context.Context, id uuid.UUID, at time.Time) error
}

// refreshReuseGrace is how long after a refresh token was rotated presenting it again
// is taken for a client retrying (two parallel refreshes, or a response lost on the
// way) rather than a replay. Inside it the request fails without revoking anything.
const refreshReuseGrace = 30 * time.Second

// Commands exposes connector write-side use cases: registration, consent, the token
// endpoint and revocation.
type Commands struct {
	cs       CommandStore
	qs       QueryStore
	admit    admission
	resource string
	log      logging.Logger
}

// NewCommands creates connector write-side use cases. resource is the MCP endpoint's
// URL; allowEmail is the sign-in allowlist.
func NewCommands(cs CommandStore, qs QueryStore, accounts *account.Queries, allowEmail auth.EmailAllowFunc, resource string, log logging.Logger) *Commands {
	return &Commands{cs: cs, qs: qs, admit: newAdmission(accounts, allowEmail), resource: resource, log: log}
}

// RecordUse records that a resolved access token was used, at most once per
// grantTouchInterval. Last use is shown on Connected apps and nothing else depends on it,
// so a failure is logged and never refuses the request.
func (c *Commands) RecordUse(ctx context.Context, access *Access) {
	now := time.Now().UTC()
	if access.lastUsedAt != nil && now.Sub(*access.lastUsedAt) <= grantTouchInterval {
		return
	}
	if err := c.cs.TouchGrant(ctx, access.GrantID, now); err != nil {
		c.log.Warn(ctx, "connector: failed recording grant use", "grant_id", access.GrantID.String(), "error", err.Error())
	}
}

// MarkPresented records that a signed-in person was shown the client on the consent
// screen, which keeps it out of the sweep of unused registrations. Only an allowlisted
// person reaches the screen, so anonymous callers cannot use this to keep their
// registrations. A failure is logged and never stops the consent screen.
func (c *Commands) MarkPresented(ctx context.Context, clientID uuid.UUID) {
	if err := c.cs.MarkClientPresented(ctx, clientID, time.Now().UTC()); err != nil {
		c.log.Warn(ctx, "connector: failed recording that a client was presented", "client_id", clientID.String(), "error", err.Error())
	}
}

// RegisterClient registers a public client (RFC 7591).
func (c *Commands) RegisterClient(ctx context.Context, registration ClientRegistration) (*Client, error) {
	name, redirectURIs, err := registration.validate()
	if err != nil {
		return nil, err
	}
	client := &Client{
		ID:           uuid.New(),
		Name:         name,
		RedirectURIs: redirectURIs,
		CreatedAt:    time.Now().UTC(),
	}
	if err := c.cs.CreateClient(ctx, client); err != nil {
		return nil, fmt.Errorf("connector: register client: %w", err)
	}
	return client, nil
}

// Approve records the person's consent to a validated authorization request and returns
// the one-time code to send back to the client.
func (c *Commands) Approve(ctx context.Context, accountID uuid.UUID, req *AuthorizationRequest) (string, error) {
	raw, hash, err := newSecret()
	if err != nil {
		return "", err
	}
	code := &AuthorizationCode{
		CodeHash:      hash,
		AccountID:     accountID,
		ClientID:      req.Client.ID,
		RedirectURI:   req.RequestedRedirectURI,
		CodeChallenge: req.CodeChallenge,
		Scopes:        req.Scopes.String(),
		Resource:      req.Resource,
		ExpiresAt:     time.Now().UTC().Add(CodeTTL),
	}
	if err := c.cs.CreateCode(ctx, code); err != nil {
		return "", fmt.Errorf("connector: store authorization code: %w", err)
	}
	return raw, nil
}

// CodeExchange is an authorization_code token request.
type CodeExchange struct {
	Code         string
	ClientID     string
	RedirectURI  string
	CodeVerifier string
	Resource     string
}

// ExchangeCode redeems an authorization code for a token pair. The code must be unused
// and unexpired, and the client, redirect URI and PKCE verifier must be the ones it was
// issued for.
//
// The code is consumed in its own committed step before anything is checked, so a
// failed attempt burns it as surely as a successful one. A code presented again after
// it was redeemed is treated as stolen: the grant it produced is revoked.
func (c *Commands) ExchangeCode(ctx context.Context, exchange CodeExchange) (*IssuedTokens, error) {
	if exchange.Code == "" || exchange.CodeVerifier == "" {
		return nil, fmt.Errorf("%w: code and code_verifier are required", ErrInvalidRequest)
	}
	client, err := lookupClient(ctx, c.qs, exchange.ClientID)
	if err != nil {
		return nil, err
	}
	if err := checkResource(exchange.Resource, c.resource); err != nil {
		return nil, err
	}

	invalid := fmt.Errorf("%w: the authorization code is invalid or expired", ErrInvalidGrant)
	hash := auth.HashToken(exchange.Code)
	now := time.Now().UTC()
	code, err := c.cs.ConsumeCode(ctx, hash, now)
	if err != nil {
		return nil, fmt.Errorf("connector: consume code: %w", err)
	}
	if code == nil {
		if err := c.revokeReplayedCode(ctx, hash, client.ID); err != nil {
			return nil, err
		}
		return nil, invalid
	}
	if err := c.checkCode(code, client.ID, exchange, now); err != nil {
		c.log.Warn(ctx, "connector: authorization code refused",
			"client_id", client.ID.String(), "account_id", code.AccountID.String(), "reason", err.Error())
		return nil, err
	}

	var issued *IssuedTokens
	err = c.cs.Do(ctx, func(txCtx context.Context) error {
		if err := c.requireAdmitted(txCtx, code.AccountID); err != nil {
			return err
		}
		scopes := storedScopes(code.Scopes)
		grantID, err := c.cs.UpsertGrant(txCtx, &Grant{
			ID:        uuid.New(),
			AccountID: code.AccountID,
			ClientID:  client.ID,
			Scopes:    scopes.String(),
			CreatedAt: now,
			UpdatedAt: now,
		})
		if err != nil {
			return fmt.Errorf("connector: record grant: %w", err)
		}
		if err := c.cs.LinkCodeGrant(txCtx, hash, grantID); err != nil {
			return fmt.Errorf("connector: link code to grant: %w", err)
		}
		issued, err = c.issue(txCtx, grantID, scopes, scopes, now)
		return err
	})
	if err != nil {
		return nil, err
	}
	return issued, nil
}

// checkCode verifies a just-consumed code against the token request.
func (c *Commands) checkCode(code *AuthorizationCode, clientID uuid.UUID, exchange CodeExchange, now time.Time) error {
	if !now.Before(code.ExpiresAt) || code.ClientID != clientID {
		return fmt.Errorf("%w: the authorization code is invalid or expired", ErrInvalidGrant)
	}
	if code.RedirectURI != "" && exchange.RedirectURI != code.RedirectURI {
		return fmt.Errorf("%w: redirect_uri does not match the authorization request", ErrInvalidGrant)
	}
	if !verifyPKCE(exchange.CodeVerifier, code.CodeChallenge) {
		return fmt.Errorf("%w: code_verifier does not match the code_challenge", ErrInvalidGrant)
	}
	if exchange.Resource != "" && code.Resource != "" && !sameResource(exchange.Resource, code.Resource) {
		return fmt.Errorf("%w: resource does not match the authorization request", ErrInvalidTarget)
	}
	return nil
}

// revokeReplayedCode handles a code that could not be consumed. When it exists, it was
// redeemed before; the grant it produced is revoked (RFC 6749 section 4.1.2), because
// either the client misbehaves or someone else holds the code.
func (c *Commands) revokeReplayedCode(ctx context.Context, hash string, clientID uuid.UUID) error {
	code, err := c.cs.GetCode(ctx, hash)
	if err != nil {
		return fmt.Errorf("connector: load replayed code: %w", err)
	}
	if code == nil || code.ClientID != clientID {
		return nil
	}
	if code.GrantID == nil {
		// Burned without producing a grant: a refused attempt, or a disconnect.
		c.log.Warn(ctx, "connector: used authorization code presented again; it produced no grant",
			"client_id", clientID.String(), "account_id", code.AccountID.String())
		return nil
	}
	if _, err := c.cs.RevokeGrant(ctx, code.AccountID, *code.GrantID, time.Now().UTC()); err != nil {
		return fmt.Errorf("connector: revoke grant after code replay: %w", err)
	}
	c.log.Warn(ctx, "connector: authorization code presented again; its grant was revoked",
		"client_id", clientID.String(), "account_id", code.AccountID.String(), "grant_id", code.GrantID.String())
	return nil
}

// RefreshExchange is a refresh_token token request.
type RefreshExchange struct {
	RefreshToken string
	ClientID     string
	// Scope, when set, narrows the new access token to a subset of the refresh token's
	// scopes. The new refresh token keeps the original scopes (RFC 6749 section 6).
	Scope    string
	Resource string
}

// Refresh rotates a refresh token: the presented one is revoked and a new pair issued.
// Presenting a refresh token that was rotated longer than refreshReuseGrace ago means
// it leaked or was replayed, so the whole grant is revoked and the person has to
// connect the client again.
func (c *Commands) Refresh(ctx context.Context, exchange RefreshExchange) (*IssuedTokens, error) {
	if exchange.RefreshToken == "" {
		return nil, fmt.Errorf("%w: refresh_token is required", ErrInvalidRequest)
	}
	client, err := lookupClient(ctx, c.qs, exchange.ClientID)
	if err != nil {
		return nil, err
	}
	if err := checkResource(exchange.Resource, c.resource); err != nil {
		return nil, err
	}

	found, err := c.qs.GetTokenGrant(ctx, auth.HashToken(exchange.RefreshToken))
	if err != nil {
		return nil, fmt.Errorf("connector: load refresh token: %w", err)
	}
	invalid := fmt.Errorf("%w: the refresh token is invalid or expired", ErrInvalidGrant)
	if found == nil || found.Token.Kind != TokenKindRefresh || found.Grant.ClientID != client.ID || found.Grant.RevokedAt != nil {
		return nil, invalid
	}
	now := time.Now().UTC()
	if found.Token.RevokedAt != nil {
		if now.Sub(*found.Token.RevokedAt) <= refreshReuseGrace {
			return nil, invalid
		}
		if _, err := c.cs.RevokeGrant(ctx, found.Grant.AccountID, found.Grant.ID, now); err != nil {
			return nil, fmt.Errorf("connector: revoke grant after refresh token reuse: %w", err)
		}
		c.log.Warn(ctx, "connector: rotated refresh token presented again; its grant was revoked",
			"client_id", client.ID.String(), "account_id", found.Grant.AccountID.String(), "grant_id", found.Grant.ID.String())
		return nil, invalid
	}
	if !found.Token.Active(now) {
		return nil, invalid
	}

	// A token is worth no more than its grant, which reconnecting may have narrowed.
	refreshScopes := storedScopes(found.Token.Scopes).Intersect(storedScopes(found.Grant.Scopes))
	accessScopes := refreshScopes
	if strings.TrimSpace(exchange.Scope) != "" {
		requested, err := ParseScopes(exchange.Scope)
		if err != nil {
			return nil, err
		}
		if !refreshScopes.Contains(requested) {
			return nil, fmt.Errorf("%w: scope exceeds what was granted", ErrInvalidScope)
		}
		accessScopes = requested
	}

	var issued *IssuedTokens
	err = c.cs.Do(ctx, func(txCtx context.Context) error {
		if err := c.requireAdmitted(txCtx, found.Grant.AccountID); err != nil {
			return err
		}
		revoked, err := c.cs.RevokeToken(txCtx, found.Token.ID, now)
		if err != nil {
			return fmt.Errorf("connector: rotate refresh token: %w", err)
		}
		// Another request rotated it first; only one of them may win.
		if revoked == 0 {
			return invalid
		}
		issued, err = c.issue(txCtx, found.Grant.ID, accessScopes, refreshScopes, now)
		return err
	})
	if err != nil {
		return nil, err
	}
	return issued, nil
}

// RevokeToken implements token revocation (RFC 7009). Revoking a refresh token
// disconnects the client, revoking an access token ends only that token. An unknown
// token, or one belonging to another client, is not an error: the caller ends up
// without it either way.
func (c *Commands) RevokeToken(ctx context.Context, raw, clientID string) error {
	if raw == "" {
		return nil
	}
	client, err := lookupClient(ctx, c.qs, clientID)
	if err != nil {
		return err
	}
	found, err := c.qs.GetTokenGrant(ctx, auth.HashToken(raw))
	if err != nil {
		return fmt.Errorf("connector: load token: %w", err)
	}
	if found == nil || found.Grant.ClientID != client.ID {
		return nil
	}
	now := time.Now().UTC()
	if found.Token.Kind == TokenKindRefresh {
		if _, err := c.cs.RevokeGrant(ctx, found.Grant.AccountID, found.Grant.ID, now); err != nil {
			return fmt.Errorf("connector: revoke grant: %w", err)
		}
		return nil
	}
	if _, err := c.cs.RevokeToken(ctx, found.Token.ID, now); err != nil {
		return fmt.Errorf("connector: revoke token: %w", err)
	}
	return nil
}

// RevokeGrant disconnects a connected app: the grant and every token issued under it
// stop working at once.
func (c *Commands) RevokeGrant(ctx context.Context, accountID, grantID uuid.UUID) error {
	revoked, err := c.cs.RevokeGrant(ctx, accountID, grantID, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("connector: revoke grant: %w", err)
	}
	if revoked == 0 {
		return ErrGrantNotFound
	}
	return nil
}

func (c *Commands) requireAdmitted(ctx context.Context, accountID uuid.UUID) error {
	admitted, err := c.admit.admits(ctx, accountID)
	if err != nil {
		return err
	}
	if !admitted {
		return fmt.Errorf("%w: the account is no longer permitted to sign in", ErrInvalidGrant)
	}
	return nil
}

// issue mints and stores an access and refresh token for a grant.
func (c *Commands) issue(ctx context.Context, grantID uuid.UUID, scopes, refreshScopes Scopes, now time.Time) (*IssuedTokens, error) {
	accessRaw, accessHash, err := newSecret()
	if err != nil {
		return nil, err
	}
	refreshRaw, refreshHash, err := newSecret()
	if err != nil {
		return nil, err
	}
	tokens := []*Token{
		{ID: uuid.New(), GrantID: grantID, Kind: TokenKindAccess, TokenHash: accessHash, Scopes: scopes.String(), IssuedAt: now, ExpiresAt: now.Add(AccessTokenTTL)},
		{ID: uuid.New(), GrantID: grantID, Kind: TokenKindRefresh, TokenHash: refreshHash, Scopes: refreshScopes.String(), IssuedAt: now, ExpiresAt: now.Add(RefreshTokenTTL)},
	}
	if err := c.cs.CreateTokens(ctx, tokens); err != nil {
		return nil, fmt.Errorf("connector: store tokens: %w", err)
	}
	return &IssuedTokens{
		AccessToken:  accessRaw,
		RefreshToken: refreshRaw,
		ExpiresIn:    AccessTokenTTL,
		Scopes:       scopes,
	}, nil
}
