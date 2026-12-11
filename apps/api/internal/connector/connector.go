// Package connector lets an AI client -- ChatGPT, Claude, Claude Code -- act on one
// account's cashflow over MCP. ta11y is its own OAuth 2.1 authorization server for it:
// clients register themselves (RFC 7591), the person consents in the web app, and the
// client receives short-lived opaque access tokens and rotating refresh tokens.
//
// Like sessions, no credential is stored in the clear: codes and tokens are persisted
// only as their SHA-256, and a grant -- one account's consent for one client -- is the
// unit the person sees as a "connected app" and can revoke.
package connector

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/lennardclaproth/ta11y/internal/auth"
)

const (
	// AccessTokenTTL keeps a leaked access token useful for an hour at most.
	AccessTokenTTL = time.Hour
	// RefreshTokenTTL bounds how long a connector may stay unused before the person has
	// to connect it again. Every refresh issues a new one, so active use never lapses.
	RefreshTokenTTL = 30 * 24 * time.Hour
	// CodeTTL bounds the gap between consent and the client redeeming the code.
	CodeTTL = 5 * time.Minute

	// tokenBytes is the entropy behind every code and token.
	tokenBytes = 32
	// grantTouchInterval is how stale a grant's last-used time may get before it is
	// refreshed, so each MCP call is not also a write.
	grantTouchInterval = time.Hour
)

// Scope is a permission a client asks for and the person grants.
type Scope string

const (
	// ScopeRead lets a client read transactions, tags, analytics and ignore rules.
	ScopeRead Scope = "read"
	// ScopeWrite lets a client tag, ignore and set the purpose of transactions, and
	// create and apply ignore rules. It implies read.
	ScopeWrite Scope = "write"
)

// SupportedScopes lists every scope, in the order they are shown.
var SupportedScopes = []Scope{ScopeRead, ScopeWrite}

// Scopes is a normalised set of scopes: deduplicated, in SupportedScopes order, and
// with write always accompanied by read.
type Scopes []Scope

// ParseScopes reads a space-separated scope parameter. An empty parameter asks for
// every scope, which the consent screen then shows in full.
func ParseScopes(raw string) (Scopes, error) {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return Scopes(slices.Clone(SupportedScopes)), nil
	}
	requested := make(map[Scope]bool, len(fields))
	for _, field := range fields {
		scope := Scope(field)
		if !slices.Contains(SupportedScopes, scope) {
			return nil, fmt.Errorf("%w: unknown scope %q", ErrInvalidScope, field)
		}
		requested[scope] = true
	}
	if requested[ScopeWrite] {
		requested[ScopeRead] = true
	}
	out := make(Scopes, 0, len(requested))
	for _, scope := range SupportedScopes {
		if requested[scope] {
			out = append(out, scope)
		}
	}
	return out, nil
}

// Has reports whether the set contains scope.
func (s Scopes) Has(scope Scope) bool {
	return slices.Contains(s, scope)
}

// Contains reports whether every scope of other is in s.
func (s Scopes) Contains(other Scopes) bool {
	for _, scope := range other {
		if !s.Has(scope) {
			return false
		}
	}
	return true
}

// Intersect returns the scopes present in both sets, in s's order. A token is worth
// no more than the grant it was issued under, which may have been narrowed since.
func (s Scopes) Intersect(other Scopes) Scopes {
	out := make(Scopes, 0, len(s))
	for _, scope := range s {
		if other.Has(scope) {
			out = append(out, scope)
		}
	}
	return out
}

// String renders the space-separated form OAuth uses on the wire and in storage.
func (s Scopes) String() string {
	parts := make([]string, len(s))
	for i, scope := range s {
		parts[i] = string(scope)
	}
	return strings.Join(parts, " ")
}

// Strings returns the scopes as plain strings.
func (s Scopes) Strings() []string {
	return strings.Fields(s.String())
}

// Client is a dynamically registered public client. Registration is open to anyone, so
// a client proves nothing about who uses it; only a grant does.
type Client struct {
	ID           uuid.UUID `db:"id"`
	Name         string    `db:"client_name"`
	RedirectURIs []string  `db:"redirect_uris"`
	CreatedAt    time.Time `db:"created_at"`
}

// Grant is one account's consent for one client: what the person sees as a connected
// app. Revoking it ends every token issued under it.
type Grant struct {
	ID         uuid.UUID  `db:"id"`
	AccountID  uuid.UUID  `db:"account_id"`
	ClientID   uuid.UUID  `db:"client_id"`
	Scopes     string     `db:"scopes"`
	CreatedAt  time.Time  `db:"created_at"`
	UpdatedAt  time.Time  `db:"updated_at"`
	LastUsedAt *time.Time `db:"last_used_at"`
	RevokedAt  *time.Time `db:"revoked_at"`
}

// ConnectedApp is a live grant together with the name of the client it was given to.
type ConnectedApp struct {
	GrantID    uuid.UUID
	ClientID   uuid.UUID
	ClientName string
	Scopes     Scopes
	CreatedAt  time.Time
	LastUsedAt *time.Time
}

// AuthorizationCode is a single-use code bound to the PKCE challenge and redirect URI it
// was issued for. Only CodeHash is stored.
type AuthorizationCode struct {
	CodeHash  string    `db:"code_hash"`
	AccountID uuid.UUID `db:"account_id"`
	ClientID  uuid.UUID `db:"client_id"`
	// GrantID is the grant the code was redeemed into, nil until then.
	GrantID *uuid.UUID `db:"grant_id"`
	// RedirectURI is the redirect_uri the authorization request named, empty when it
	// named none; the token request must then repeat it exactly (RFC 6749 4.1.3).
	RedirectURI   string     `db:"redirect_uri"`
	CodeChallenge string     `db:"code_challenge"`
	Scopes        string     `db:"scopes"`
	Resource      string     `db:"resource"`
	ExpiresAt     time.Time  `db:"expires_at"`
	ConsumedAt    *time.Time `db:"consumed_at"`
}

// TokenKind tells access tokens and refresh tokens apart.
type TokenKind string

const (
	// TokenKindAccess authenticates MCP requests.
	TokenKindAccess TokenKind = "access"
	// TokenKindRefresh buys a new token pair at the token endpoint.
	TokenKindRefresh TokenKind = "refresh"
)

// Token is a stored access or refresh token. Only TokenHash is stored.
type Token struct {
	ID        uuid.UUID  `db:"id"`
	GrantID   uuid.UUID  `db:"grant_id"`
	Kind      TokenKind  `db:"kind"`
	TokenHash string     `db:"token_hash"`
	Scopes    string     `db:"scopes"`
	IssuedAt  time.Time  `db:"issued_at"`
	ExpiresAt time.Time  `db:"expires_at"`
	RevokedAt *time.Time `db:"revoked_at"`
}

// Active reports whether the token may still be used at the given time.
func (t *Token) Active(now time.Time) bool {
	return t.RevokedAt == nil && now.Before(t.ExpiresAt)
}

// TokenGrant is a stored token with the grant and client it was issued under, which is
// everything needed to decide whether it still authenticates.
type TokenGrant struct {
	Token      Token
	Grant      Grant
	ClientName string
}

// IssuedTokens is a fresh token pair. The raw tokens exist only in this value.
type IssuedTokens struct {
	AccessToken  string
	RefreshToken string
	ExpiresIn    time.Duration
	Scopes       Scopes
}

// Access is a verified access token: who the caller acts for, through which client, and
// with which scopes. It is what MCP tool handlers authorise against.
type Access struct {
	AccountID  uuid.UUID
	GrantID    uuid.UUID
	ClientID   uuid.UUID
	ClientName string
	Scopes     Scopes
	ExpiresAt  time.Time
	// lastUsedAt is the grant's last recorded use, which RecordUse refreshes.
	lastUsedAt *time.Time
}

// newSecret returns a random URL-safe secret and its stored hash.
func newSecret() (raw, hash string, err error) {
	buf := make([]byte, tokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("connector: generate secret: %w", err)
	}
	raw = base64.RawURLEncoding.EncodeToString(buf)
	return raw, auth.HashToken(raw), nil
}

// storedScopes reads scopes written by this package. They were validated on the
// way in, so anything unknown is dropped rather than failing a request.
func storedScopes(raw string) Scopes {
	out := Scopes{}
	for _, field := range strings.Fields(raw) {
		scope := Scope(field)
		if slices.Contains(SupportedScopes, scope) && !out.Has(scope) {
			out = append(out, scope)
		}
	}
	return out
}
