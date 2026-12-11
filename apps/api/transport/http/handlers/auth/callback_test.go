package auth_test

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lennardclaproth/ta11y/internal/account"
	"github.com/lennardclaproth/ta11y/internal/auth"
	"github.com/lennardclaproth/ta11y/internal/logging"
	httpx "github.com/lennardclaproth/ta11y/transport/http"
	authhttp "github.com/lennardclaproth/ta11y/transport/http/handlers/auth"
)

const (
	testClientID    = "ta11y-test"
	testFrontend    = "https://app.example.test/"
	testProvider    = "test"
	plantedRedirect = "https://evil.example"
)

// The flow cookie is not signed, so whoever can set it can put anything in it. A
// successful sign-in must still land on the configured frontend, never on a target
// carried by the cookie (the field it used to be read from, "r", is planted here).
func TestCallbackRedirectsToTheFrontendIgnoringAPlantedTarget(t *testing.T) {
	flow, err := auth.NewFlow(testProvider)
	if err != nil {
		t.Fatalf("NewFlow: %v", err)
	}
	issuer := newFakeIssuer(t, flow.Nonce)
	registry, err := auth.NewRegistry(t.Context(), []auth.ProviderConfig{{
		Slug:         testProvider,
		Issuer:       issuer.URL,
		ClientID:     testClientID,
		ClientSecret: "secret",
		RedirectURL:  "https://api.example.test/auth/test/callback",
	}})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}

	accounts := &memoryAccounts{byID: map[uuid.UUID]*account.Account{}}
	sessions := &memorySessions{}
	commands := auth.NewCommands(sessions, sessions, account.NewQueries(accounts), account.NewCommands(accounts, nil), time.Hour, nil)

	mux := http.NewServeMux()
	mux.Handle("GET /auth/{provider}/callback", authhttp.Callback(
		logging.NewSlogLogger(slog.LevelError), registry, commands, httpx.CookieSettings{}, testFrontend))

	req := httptest.NewRequest(http.MethodGet,
		"/auth/test/callback?code=code-1&state="+url.QueryEscape(flow.State), nil)
	req.AddCookie(&http.Cookie{Name: httpx.FlowCookieName, Value: plantFlowCookie(t, flow)})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusFound)
	}
	if got := rec.Header().Get("Location"); got != testFrontend {
		t.Fatalf("Location = %q, want %q", got, testFrontend)
	}
	if !hasCookie(rec.Result().Cookies(), httpx.SessionCookieName) {
		t.Fatalf("no session cookie issued; the sign-in itself must have failed")
	}
}

// plantFlowCookie encodes the flow the way Flow.Encode does, plus a redirect target.
func plantFlowCookie(t *testing.T, flow *auth.Flow) string {
	t.Helper()
	raw, err := json.Marshal(flow)
	if err != nil {
		t.Fatalf("marshal flow: %v", err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatalf("unmarshal flow: %v", err)
	}
	fields["r"] = plantedRedirect
	raw, err = json.Marshal(fields)
	if err != nil {
		t.Fatalf("marshal planted flow: %v", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

func hasCookie(cookies []*http.Cookie, name string) bool {
	for _, c := range cookies {
		if c.Name == name && c.Value != "" {
			return true
		}
	}
	return false
}

// newFakeIssuer serves OIDC discovery, a JWKS and a token endpoint that answers any code
// with an RS256 ID token for a verified address, carrying the given nonce.
func newFakeIssuer(t *testing.T, nonce string) *httptest.Server {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	var server *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{
			"issuer":                                server.URL,
			"authorization_endpoint":                server.URL + "/authorize",
			"token_endpoint":                        server.URL + "/token",
			"jwks_uri":                              server.URL + "/jwks",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "k1",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}}})
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, _ *http.Request) {
		now := time.Now()
		idToken := signRS256(t, key, map[string]any{
			"iss": server.URL, "sub": "subject-1", "aud": testClientID,
			"iat": now.Unix(), "exp": now.Add(time.Hour).Unix(), "nonce": nonce,
			"email": "user@example.test", "email_verified": true,
		})
		writeJSON(w, map[string]any{
			"access_token": "access", "token_type": "Bearer", "expires_in": 3600, "id_token": idToken,
		})
	})
	server = httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func signRS256(t *testing.T, key *rsa.PrivateKey, claims map[string]any) string {
	t.Helper()
	header, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": "k1"})
	payload, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("marshal claims: %v", err)
	}
	signingInput := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
	digest := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// memoryAccounts is the smallest account store a sign-in needs.
type memoryAccounts struct {
	byID map[uuid.UUID]*account.Account
}

func (m *memoryAccounts) Create(_ context.Context, acc *account.Account) error {
	m.byID[acc.ID] = acc
	return nil
}

func (m *memoryAccounts) SetEmail(_ context.Context, id uuid.UUID, email string) error {
	m.byID[id].Email = &email
	return nil
}

func (m *memoryAccounts) Delete(_ context.Context, id uuid.UUID) ([]string, error) {
	delete(m.byID, id)
	return nil, nil
}

func (m *memoryAccounts) Exists(_ context.Context, id uuid.UUID) (bool, error) {
	_, ok := m.byID[id]
	return ok, nil
}

func (m *memoryAccounts) GetByID(_ context.Context, id uuid.UUID) (*account.Account, error) {
	if acc, ok := m.byID[id]; ok {
		return acc, nil
	}
	return nil, account.ErrAccountNotFound
}

func (m *memoryAccounts) GetByEmail(_ context.Context, email string) (*account.Account, error) {
	for _, acc := range m.byID {
		if acc.Email != nil && strings.EqualFold(*acc.Email, email) {
			return acc, nil
		}
	}
	return nil, account.ErrAccountNotFound
}

func (m *memoryAccounts) List(_ context.Context) ([]*account.Account, error) {
	list := make([]*account.Account, 0, len(m.byID))
	for _, acc := range m.byID {
		list = append(list, acc)
	}
	return list, nil
}

// memorySessions holds identities and sessions for one sign-in.
type memorySessions struct {
	identities []*auth.Identity
	sessions   []*auth.Session
}

func (m *memorySessions) GetByIssuerSubject(_ context.Context, issuer, subject string) (*auth.Identity, error) {
	for _, identity := range m.identities {
		if identity.Issuer == issuer && identity.Subject == subject {
			return identity, nil
		}
	}
	return nil, auth.ErrIdentityNotFound
}

func (m *memorySessions) CreateIdentity(_ context.Context, identity *auth.Identity) error {
	m.identities = append(m.identities, identity)
	return nil
}

func (m *memorySessions) TouchLastLogin(context.Context, uuid.UUID, time.Time) error { return nil }

func (m *memorySessions) CreateSession(_ context.Context, session *auth.Session) error {
	m.sessions = append(m.sessions, session)
	return nil
}

func (m *memorySessions) GetByTokenHash(context.Context, string) (*auth.Session, error) {
	return nil, auth.ErrSessionNotFound
}

func (m *memorySessions) Revoke(context.Context, string, time.Time) error { return nil }

func (m *memorySessions) RevokeAllForAccount(context.Context, uuid.UUID, time.Time) error {
	return nil
}

func (m *memorySessions) TouchLastSeen(context.Context, uuid.UUID, time.Time) error { return nil }
