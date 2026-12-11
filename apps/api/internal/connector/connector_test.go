package connector

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lennardclaproth/ta11y/internal/account"
	"github.com/lennardclaproth/ta11y/internal/logging"
)

const testResource = "https://ta11y.example.com/api/mcp"

// memoryStore is an in-memory connector store.
type memoryStore struct {
	clients map[uuid.UUID]*Client
	codes   map[string]*AuthorizationCode
	grants  map[uuid.UUID]*Grant
	tokens  map[string]*Token
}

func newMemoryStore() *memoryStore {
	return &memoryStore{
		clients: map[uuid.UUID]*Client{},
		codes:   map[string]*AuthorizationCode{},
		grants:  map[uuid.UUID]*Grant{},
		tokens:  map[string]*Token{},
	}
}

func (s *memoryStore) Do(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }

func (s *memoryStore) CreateClient(_ context.Context, client *Client) error {
	s.clients[client.ID] = client
	return nil
}

func (s *memoryStore) GetClient(_ context.Context, id uuid.UUID) (*Client, error) {
	return s.clients[id], nil
}

func (s *memoryStore) CreateCode(_ context.Context, code *AuthorizationCode) error {
	s.codes[code.CodeHash] = code
	return nil
}

func (s *memoryStore) ConsumeCode(_ context.Context, hash string, at time.Time) (*AuthorizationCode, error) {
	code, ok := s.codes[hash]
	if !ok || code.ConsumedAt != nil {
		return nil, nil
	}
	code.ConsumedAt = &at
	copied := *code
	return &copied, nil
}

func (s *memoryStore) GetCode(_ context.Context, hash string) (*AuthorizationCode, error) {
	code, ok := s.codes[hash]
	if !ok {
		return nil, nil
	}
	copied := *code
	return &copied, nil
}

func (s *memoryStore) LinkCodeGrant(_ context.Context, hash string, grantID uuid.UUID) error {
	s.codes[hash].GrantID = &grantID
	return nil
}

func (s *memoryStore) UpsertGrant(_ context.Context, grant *Grant) (uuid.UUID, error) {
	for _, existing := range s.grants {
		if existing.AccountID == grant.AccountID && existing.ClientID == grant.ClientID && existing.RevokedAt == nil {
			existing.Scopes = grant.Scopes
			return existing.ID, nil
		}
	}
	copied := *grant
	s.grants[grant.ID] = &copied
	return grant.ID, nil
}

func (s *memoryStore) TouchGrant(_ context.Context, id uuid.UUID, at time.Time) error {
	s.grants[id].LastUsedAt = &at
	return nil
}

func (s *memoryStore) MarkClientPresented(_ context.Context, _ uuid.UUID, _ time.Time) error {
	return nil
}

func (s *memoryStore) CreateTokens(_ context.Context, tokens []*Token) error {
	for _, token := range tokens {
		copied := *token
		s.tokens[token.TokenHash] = &copied
	}
	return nil
}

func (s *memoryStore) RevokeToken(_ context.Context, id uuid.UUID, at time.Time) (int, error) {
	for _, token := range s.tokens {
		if token.ID == id && token.RevokedAt == nil {
			token.RevokedAt = &at
			return 1, nil
		}
	}
	return 0, nil
}

func (s *memoryStore) RevokeGrant(_ context.Context, accountID, grantID uuid.UUID, at time.Time) (int, error) {
	grant, ok := s.grants[grantID]
	if !ok || grant.AccountID != accountID || grant.RevokedAt != nil {
		return 0, nil
	}
	grant.RevokedAt = &at
	for _, token := range s.tokens {
		if token.GrantID == grantID && token.RevokedAt == nil {
			token.RevokedAt = &at
		}
	}
	for _, code := range s.codes {
		if code.AccountID == grant.AccountID && code.ClientID == grant.ClientID && code.ConsumedAt == nil {
			code.ConsumedAt = &at
		}
	}
	return 1, nil
}

func (s *memoryStore) GetTokenGrant(_ context.Context, hash string) (*TokenGrant, error) {
	token, ok := s.tokens[hash]
	if !ok {
		return nil, nil
	}
	grant := s.grants[token.GrantID]
	return &TokenGrant{Token: *token, Grant: *grant, ClientName: s.clients[grant.ClientID].Name}, nil
}

func (s *memoryStore) ListConnectedApps(_ context.Context, accountID uuid.UUID) ([]ConnectedApp, error) {
	var apps []ConnectedApp
	for _, grant := range s.grants {
		if grant.AccountID == accountID && grant.RevokedAt == nil {
			apps = append(apps, ConnectedApp{GrantID: grant.ID, ClientID: grant.ClientID, ClientName: s.clients[grant.ClientID].Name, Scopes: storedScopes(grant.Scopes)})
		}
	}
	return apps, nil
}

// ageRevocations moves every token revocation back by d.
func (s *memoryStore) ageRevocations(d time.Duration) {
	for _, token := range s.tokens {
		if token.RevokedAt != nil {
			aged := token.RevokedAt.Add(-d)
			token.RevokedAt = &aged
		}
	}
}

// accountStore holds one account.
type accountStore struct{ acc *account.Account }

func (s accountStore) Exists(_ context.Context, id uuid.UUID) (bool, error) {
	return s.acc.ID == id, nil
}

func (s accountStore) GetByID(_ context.Context, id uuid.UUID) (*account.Account, error) {
	if s.acc.ID != id {
		return nil, account.ErrAccountNotFound
	}
	return s.acc, nil
}

func (s accountStore) GetByEmail(_ context.Context, _ string) (*account.Account, error) {
	return s.acc, nil
}

func (s accountStore) List(_ context.Context) ([]*account.Account, error) {
	return []*account.Account{s.acc}, nil
}

type fixture struct {
	store    *memoryStore
	commands *Commands
	queries  *Queries
	account  uuid.UUID
	allowed  *bool
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	email := "me@example.com"
	acc := &account.Account{ID: uuid.New(), Email: &email}
	allowed := true
	allow := func(string) bool { return allowed }
	store := newMemoryStore()
	accounts := account.NewQueries(accountStore{acc: acc})
	log := logging.NewSlogLogger(slog.LevelError)
	return &fixture{
		store:    store,
		commands: NewCommands(store, store, accounts, allow, testResource, log),
		queries:  NewQueries(store, accounts, allow, testResource),
		account:  acc.ID,
		allowed:  &allowed,
	}
}

func challengeFor(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

const testVerifier = "a-very-long-verifier-that-is-at-least-forty-three-chars-long-0123"

// connect registers a client, approves it and redeems the code.
func (f *fixture) connect(t *testing.T, scope string) (*Client, *IssuedTokens) {
	t.Helper()
	ctx := context.Background()
	client, err := f.commands.RegisterClient(ctx, ClientRegistration{Name: "Claude", RedirectURIs: []string{"https://claude.ai/api/mcp/auth_callback"}})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	req, err := f.queries.ValidateAuthorization(ctx, AuthorizationParams{
		ResponseType:        "code",
		ClientID:            client.ID.String(),
		RedirectURI:         "https://claude.ai/api/mcp/auth_callback",
		Scope:               scope,
		CodeChallenge:       challengeFor(testVerifier),
		CodeChallengeMethod: "S256",
		Resource:            testResource,
	})
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	code, err := f.commands.Approve(ctx, f.account, req)
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	issued, err := f.commands.ExchangeCode(ctx, CodeExchange{
		Code:         code,
		ClientID:     client.ID.String(),
		RedirectURI:  "https://claude.ai/api/mcp/auth_callback",
		CodeVerifier: testVerifier,
	})
	if err != nil {
		t.Fatalf("exchange: %v", err)
	}
	return client, issued
}

func TestParseScopes(t *testing.T) {
	cases := []struct {
		raw     string
		want    string
		wantErr bool
	}{
		{"", "read write", false},
		{"read", "read", false},
		{"write", "read write", false},
		{"write read write", "read write", false},
		{"admin", "", true},
	}
	for _, tc := range cases {
		got, err := ParseScopes(tc.raw)
		if (err != nil) != tc.wantErr {
			t.Fatalf("ParseScopes(%q) error = %v", tc.raw, err)
		}
		if err == nil && got.String() != tc.want {
			t.Fatalf("ParseScopes(%q) = %q, want %q", tc.raw, got.String(), tc.want)
		}
	}
}

func TestValidateRedirectURI(t *testing.T) {
	cases := map[string]bool{
		"https://claude.ai/api/mcp/auth_callback": true,
		"http://localhost:33418/callback":         true,
		"http://127.0.0.1:5000/cb":                true,
		"http://example.com/cb":                   false,
		"https://example.com/cb#frag":             false,
		"javascript:alert(1)":                     false,
		"/relative":                               false,
		"https://user:pass@example.com/cb":        false,
	}
	for raw, ok := range cases {
		if err := validateRedirectURI(raw); (err == nil) != ok {
			t.Fatalf("validateRedirectURI(%q) = %v, want ok=%v", raw, err, ok)
		}
	}
}

func TestRedirectURIMatchesLoopbackOnAnyPort(t *testing.T) {
	if !redirectURIMatches("http://localhost:1234/callback", "http://localhost:9876/callback") {
		t.Fatal("a loopback redirect should match on any port")
	}
	if redirectURIMatches("http://localhost:1234/callback", "http://localhost:9876/other") {
		t.Fatal("a loopback redirect must keep its path")
	}
	if redirectURIMatches("https://claude.ai/cb", "https://claude.ai/cb2") {
		t.Fatal("an https redirect must match exactly")
	}
}

func TestRegisterRefusesConfidentialClients(t *testing.T) {
	f := newFixture(t)
	_, err := f.commands.RegisterClient(context.Background(), ClientRegistration{
		RedirectURIs:            []string{"https://chatgpt.com/connector_platform_oauth_redirect"},
		TokenEndpointAuthMethod: "client_secret_basic",
	})
	if !errors.Is(err, ErrInvalidClientMetadata) {
		t.Fatalf("err = %v, want ErrInvalidClientMetadata", err)
	}
}

func TestValidateAuthorizationNeverTrustsAnUnregisteredRedirect(t *testing.T) {
	f := newFixture(t)
	client, err := f.commands.RegisterClient(context.Background(), ClientRegistration{RedirectURIs: []string{"https://claude.ai/cb"}})
	if err != nil {
		t.Fatal(err)
	}
	req, err := f.queries.ValidateAuthorization(context.Background(), AuthorizationParams{
		ResponseType: "code", ClientID: client.ID.String(), RedirectURI: "https://evil.example.com/cb",
		CodeChallenge: challengeFor(testVerifier), CodeChallengeMethod: "S256",
	})
	if req != nil || !errors.Is(err, ErrInvalidRedirectURI) {
		t.Fatalf("req = %v, err = %v; want no request and ErrInvalidRedirectURI", req, err)
	}
}

func TestValidateAuthorizationRequiresS256(t *testing.T) {
	f := newFixture(t)
	client, err := f.commands.RegisterClient(context.Background(), ClientRegistration{RedirectURIs: []string{"https://claude.ai/cb"}})
	if err != nil {
		t.Fatal(err)
	}
	req, err := f.queries.ValidateAuthorization(context.Background(), AuthorizationParams{
		ResponseType: "code", ClientID: client.ID.String(), RedirectURI: "https://claude.ai/cb",
		CodeChallenge: testVerifier, CodeChallengeMethod: "plain", State: "xyz",
	})
	if req == nil || req.State != "xyz" || !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("req = %v, err = %v; want a redirectable ErrInvalidRequest", req, err)
	}
}

func TestExchangeAndResolve(t *testing.T) {
	f := newFixture(t)
	_, issued := f.connect(t, "read write")

	access, err := f.queries.ResolveAccessToken(context.Background(), issued.AccessToken)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if access.AccountID != f.account || !access.Scopes.Has(ScopeWrite) || access.ClientName != "Claude" {
		t.Fatalf("access = %+v", access)
	}
	if _, err := f.queries.ResolveAccessToken(context.Background(), issued.RefreshToken); !errors.Is(err, ErrTokenInvalid) {
		t.Fatalf("a refresh token must not authenticate MCP requests, err = %v", err)
	}
	if used := f.store.grants[access.GrantID].LastUsedAt; used != nil {
		t.Fatalf("resolving a token must not record use, last used = %v", used)
	}

	f.commands.RecordUse(context.Background(), access)
	first := f.store.grants[access.GrantID].LastUsedAt
	if first == nil {
		t.Fatal("RecordUse did not record the grant's use")
	}
	again, err := f.queries.ResolveAccessToken(context.Background(), issued.AccessToken)
	if err != nil {
		t.Fatalf("resolve again: %v", err)
	}
	f.commands.RecordUse(context.Background(), again)
	if f.store.grants[access.GrantID].LastUsedAt != first {
		t.Fatal("a use inside the touch interval must not be recorded again")
	}
}

func TestCodeRedeemsOnceAndChecksPKCE(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	client, err := f.commands.RegisterClient(ctx, ClientRegistration{RedirectURIs: []string{"https://claude.ai/cb"}})
	if err != nil {
		t.Fatal(err)
	}
	req, err := f.queries.ValidateAuthorization(ctx, AuthorizationParams{
		ResponseType: "code", ClientID: client.ID.String(), RedirectURI: "https://claude.ai/cb",
		CodeChallenge: challengeFor(testVerifier), CodeChallengeMethod: "S256",
	})
	if err != nil {
		t.Fatal(err)
	}
	code, err := f.commands.Approve(ctx, f.account, req)
	if err != nil {
		t.Fatal(err)
	}

	wrong := strings.Repeat("x", 50)
	if _, err := f.commands.ExchangeCode(ctx, CodeExchange{Code: code, ClientID: client.ID.String(), CodeVerifier: wrong}); !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("wrong verifier: err = %v, want ErrInvalidGrant", err)
	}
	// The failed attempt burned the code: the right verifier no longer redeems it.
	if _, err := f.commands.ExchangeCode(ctx, CodeExchange{Code: code, ClientID: client.ID.String(), CodeVerifier: testVerifier}); !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("second redemption: err = %v, want ErrInvalidGrant", err)
	}
}

func TestRefreshRotatesAndReuseRevokesTheGrant(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	client, issued := f.connect(t, "read write")

	rotated, err := f.commands.Refresh(ctx, RefreshExchange{RefreshToken: issued.RefreshToken, ClientID: client.ID.String()})
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if rotated.RefreshToken == issued.RefreshToken {
		t.Fatal("refresh token was not rotated")
	}

	// Inside the grace window a repeat is a retrying client: refused, nothing revoked.
	if _, err := f.commands.Refresh(ctx, RefreshExchange{RefreshToken: issued.RefreshToken, ClientID: client.ID.String()}); !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("repeat inside grace: err = %v, want ErrInvalidGrant", err)
	}
	if _, err := f.queries.ResolveAccessToken(ctx, rotated.AccessToken); err != nil {
		t.Fatalf("a repeat inside the grace window must not revoke the grant, err = %v", err)
	}

	// Later, the same repeat is a replay.
	f.store.ageRevocations(time.Minute)
	if _, err := f.commands.Refresh(ctx, RefreshExchange{RefreshToken: issued.RefreshToken, ClientID: client.ID.String()}); !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("reused refresh token: err = %v, want ErrInvalidGrant", err)
	}
	if _, err := f.queries.ResolveAccessToken(ctx, rotated.AccessToken); !errors.Is(err, ErrTokenInvalid) {
		t.Fatalf("after reuse the whole grant must be revoked, err = %v", err)
	}
}

func TestRefreshCannotWidenScope(t *testing.T) {
	f := newFixture(t)
	client, issued := f.connect(t, "read")
	_, err := f.commands.Refresh(context.Background(), RefreshExchange{RefreshToken: issued.RefreshToken, ClientID: client.ID.String(), Scope: "read write"})
	if !errors.Is(err, ErrInvalidScope) {
		t.Fatalf("err = %v, want ErrInvalidScope", err)
	}
}

func TestRevokeGrantEndsAccess(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	_, issued := f.connect(t, "read")

	apps, err := f.queries.ConnectedApps(ctx, f.account)
	if err != nil || len(apps) != 1 {
		t.Fatalf("apps = %v, err = %v", apps, err)
	}
	if err := f.commands.RevokeGrant(ctx, f.account, apps[0].GrantID); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if _, err := f.queries.ResolveAccessToken(ctx, issued.AccessToken); !errors.Is(err, ErrTokenInvalid) {
		t.Fatalf("revoked app's token still works, err = %v", err)
	}
	if err := f.commands.RevokeGrant(ctx, uuid.New(), apps[0].GrantID); !errors.Is(err, ErrGrantNotFound) {
		t.Fatalf("another account revoking: err = %v, want ErrGrantNotFound", err)
	}
}

func TestResolveRechecksTheAllowlist(t *testing.T) {
	f := newFixture(t)
	_, issued := f.connect(t, "read")
	*f.allowed = false
	if _, err := f.queries.ResolveAccessToken(context.Background(), issued.AccessToken); !errors.Is(err, ErrTokenInvalid) {
		t.Fatalf("err = %v, want ErrTokenInvalid once the email is off the allowlist", err)
	}
}

// approveCode registers a client and approves a request for it, returning the client and
// the raw code. redirectURI is what the authorization request named, possibly nothing.
func (f *fixture) approveCode(t *testing.T, scope, redirectURI string) (*Client, string) {
	t.Helper()
	ctx := context.Background()
	client, err := f.commands.RegisterClient(ctx, ClientRegistration{Name: "Claude", RedirectURIs: []string{"https://claude.ai/cb"}})
	if err != nil {
		t.Fatal(err)
	}
	req, err := f.queries.ValidateAuthorization(ctx, AuthorizationParams{
		ResponseType: "code", ClientID: client.ID.String(), RedirectURI: redirectURI, Scope: scope,
		CodeChallenge: challengeFor(testVerifier), CodeChallengeMethod: "S256",
	})
	if err != nil {
		t.Fatal(err)
	}
	code, err := f.commands.Approve(ctx, f.account, req)
	if err != nil {
		t.Fatal(err)
	}
	return client, code
}

func TestReplayedCodeRevokesItsGrant(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	client, code := f.approveCode(t, "read", "https://claude.ai/cb")
	exchange := CodeExchange{Code: code, ClientID: client.ID.String(), RedirectURI: "https://claude.ai/cb", CodeVerifier: testVerifier}
	issued, err := f.commands.ExchangeCode(ctx, exchange)
	if err != nil {
		t.Fatalf("exchange: %v", err)
	}
	if _, err := f.commands.ExchangeCode(ctx, exchange); !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("replay: err = %v, want ErrInvalidGrant", err)
	}
	if _, err := f.queries.ResolveAccessToken(ctx, issued.AccessToken); !errors.Is(err, ErrTokenInvalid) {
		t.Fatalf("tokens from a replayed code must stop working, err = %v", err)
	}
}

func TestRedirectURIBoundToTheCodeMustBeRepeated(t *testing.T) {
	f := newFixture(t)
	client, code := f.approveCode(t, "read", "https://claude.ai/cb")
	_, err := f.commands.ExchangeCode(context.Background(), CodeExchange{Code: code, ClientID: client.ID.String(), CodeVerifier: testVerifier})
	if !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("missing redirect_uri: err = %v, want ErrInvalidGrant", err)
	}
}

func TestRedirectURINotNamedNeedNotBeRepeated(t *testing.T) {
	f := newFixture(t)
	client, code := f.approveCode(t, "read", "")
	if _, err := f.commands.ExchangeCode(context.Background(), CodeExchange{Code: code, ClientID: client.ID.String(), CodeVerifier: testVerifier}); err != nil {
		t.Fatalf("exchange: %v", err)
	}
}

func TestDisconnectBurnsPendingCodes(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	client, _ := f.connect(t, "read")
	req, err := f.queries.ValidateAuthorization(ctx, AuthorizationParams{
		ResponseType: "code", ClientID: client.ID.String(), RedirectURI: "https://claude.ai/api/mcp/auth_callback",
		CodeChallenge: challengeFor(testVerifier), CodeChallengeMethod: "S256",
	})
	if err != nil {
		t.Fatal(err)
	}
	code, err := f.commands.Approve(ctx, f.account, req)
	if err != nil {
		t.Fatal(err)
	}
	apps, _ := f.queries.ConnectedApps(ctx, f.account)
	if err := f.commands.RevokeGrant(ctx, f.account, apps[0].GrantID); err != nil {
		t.Fatal(err)
	}
	_, err = f.commands.ExchangeCode(ctx, CodeExchange{Code: code, ClientID: client.ID.String(), RedirectURI: "https://claude.ai/api/mcp/auth_callback", CodeVerifier: testVerifier})
	if !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("a code approved before disconnecting must not reconnect, err = %v", err)
	}
}

func TestReconnectingWithFewerScopesNarrowsOldTokens(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	client, first := f.connect(t, "read write")

	req, err := f.queries.ValidateAuthorization(ctx, AuthorizationParams{
		ResponseType: "code", ClientID: client.ID.String(), RedirectURI: "https://claude.ai/api/mcp/auth_callback", Scope: "read",
		CodeChallenge: challengeFor(testVerifier), CodeChallengeMethod: "S256",
	})
	if err != nil {
		t.Fatal(err)
	}
	code, err := f.commands.Approve(ctx, f.account, req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.commands.ExchangeCode(ctx, CodeExchange{Code: code, ClientID: client.ID.String(), RedirectURI: "https://claude.ai/api/mcp/auth_callback", CodeVerifier: testVerifier}); err != nil {
		t.Fatal(err)
	}

	access, err := f.queries.ResolveAccessToken(ctx, first.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if access.Scopes.Has(ScopeWrite) {
		t.Fatal("an old token kept write after the person reconnected with read only")
	}
	refreshed, err := f.commands.Refresh(ctx, RefreshExchange{RefreshToken: first.RefreshToken, ClientID: client.ID.String()})
	if err != nil {
		t.Fatal(err)
	}
	if refreshed.Scopes.Has(ScopeWrite) {
		t.Fatal("refreshing an old token regained write")
	}
}

func TestNarrowedRefreshKeepsTheRefreshTokensScope(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	client, issued := f.connect(t, "read write")
	narrowed, err := f.commands.Refresh(ctx, RefreshExchange{RefreshToken: issued.RefreshToken, ClientID: client.ID.String(), Scope: "read"})
	if err != nil {
		t.Fatal(err)
	}
	if narrowed.Scopes.Has(ScopeWrite) {
		t.Fatal("the access token was not narrowed")
	}
	again, err := f.commands.Refresh(ctx, RefreshExchange{RefreshToken: narrowed.RefreshToken, ClientID: client.ID.String()})
	if err != nil {
		t.Fatal(err)
	}
	if !again.Scopes.Has(ScopeWrite) {
		t.Fatal("the new refresh token lost the original scope (RFC 6749 section 6)")
	}
}

func TestRegisterRefusesAnOversizedRedirectURI(t *testing.T) {
	f := newFixture(t)
	_, err := f.commands.RegisterClient(context.Background(), ClientRegistration{
		RedirectURIs: []string{"https://claude.ai/" + strings.Repeat("x", maxRedirectURILength)},
	})
	if !errors.Is(err, ErrInvalidRedirectURI) {
		t.Fatalf("err = %v, want ErrInvalidRedirectURI", err)
	}
}
