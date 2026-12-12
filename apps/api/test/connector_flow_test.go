//go:build integration

package integration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lennardclaproth/ta11y/internal/account"
	"github.com/lennardclaproth/ta11y/internal/auth"
	"github.com/lennardclaproth/ta11y/internal/cashflow"
	"github.com/lennardclaproth/ta11y/internal/connector"
	"github.com/lennardclaproth/ta11y/internal/logging"
	"github.com/lennardclaproth/ta11y/internal/marketdata"
	"github.com/lennardclaproth/ta11y/internal/money"
	"github.com/lennardclaproth/ta11y/internal/portfolio"
	"github.com/lennardclaproth/ta11y/internal/storage"
	connectorhttp "github.com/lennardclaproth/ta11y/transport/http/handlers/connector"
	mcptransport "github.com/lennardclaproth/ta11y/transport/mcp"
)

const (
	flowBaseURL     = "https://ta11y.example.com/api"
	flowFrontendURL = "https://ta11y.example.com"
	flowRedirectURI = "https://claude.ai/api/mcp/auth_callback"
	flowVerifier    = "a-very-long-verifier-that-is-at-least-forty-three-chars-long-0123"
)

// connectorServer wires the connector's HTTP endpoints and the MCP endpoint over a real
// database, as registerConnectorRoutes does. Session-cookie routes get the signed-in
// account through a stand-in for the auth middleware.
type connectorServer struct {
	t         *testing.T
	handler   http.Handler
	commands  *connector.Commands
	accountID uuid.UUID
	db        *storage.DB
}

func newConnectorServer(t *testing.T) *connectorServer {
	t.Helper()
	db := newTestDB(t)
	accountID := seedCashflowAccount(t, db, "me@example.com")
	log := logging.NewSlogLogger(slog.LevelError)

	endpoints, err := connectorhttp.NewEndpoints(flowBaseURL)
	if err != nil {
		t.Fatal(err)
	}
	store := storage.NewSQLXConnectorStore(db)
	accounts := account.NewQueries(storage.NewSQLXAccountStore(db))
	allow := func(string) bool { return true }
	commands := connector.NewCommands(store, store, accounts, allow, endpoints.Resource, log)
	queries := connector.NewQueries(store, accounts, allow, endpoints.Resource)

	cashflowStore := storage.NewSQLXCashflowStore(db)
	ruleStore := storage.NewSQLXCashflowIgnoreRuleStore(db)

	signedIn := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := auth.WithPrincipal(r.Context(), &auth.Principal{AccountID: accountID, Email: "me@example.com"})
			h.ServeHTTP(w, r.WithContext(ctx))
		})
	}

	mux := http.NewServeMux()
	mux.Handle("POST /oauth/register", connectorhttp.RegisterClient(log, commands, 0))
	mux.Handle("GET /oauth/authorize", connectorhttp.Authorize(log, queries, endpoints, flowFrontendURL))
	mux.Handle("POST /oauth/token", connectorhttp.Token(log, commands))
	mux.Handle("POST /oauth/revoke", connectorhttp.Revoke(log, commands))
	mux.Handle("GET /oauth/consent", signedIn(connectorhttp.ConsentDetails(log, queries, commands)))
	mux.Handle("POST /oauth/consent", signedIn(connectorhttp.ConsentDecision(log, queries, commands, endpoints)))
	mux.Handle("GET /connected-apps", signedIn(connectorhttp.GetConnectedApps(log, queries)))
	mux.Handle("DELETE /connected-apps/{app_id}", signedIn(connectorhttp.RevokeConnectedApp(log, commands)))
	mux.Handle("/mcp", mcptransport.NewHandler(log, mcptransport.Deps{
		Connector:        queries,
		ConnectorUse:     commands,
		CashflowQueries:  cashflow.NewQueries(cashflowStore, ruleStore),
		CashflowCommands: cashflow.NewCommands(cashflowStore, cashflowStore, ruleStore, ruleStore, accounts),
		PortfolioQueries: portfolio.NewQueries(storage.NewSQLXPortfolioStore(db), marketdata.NewQueries(storage.NewSQLXMarketDataStore(db), nil)),
	}, "test", endpoints.ResourceMetadata))

	return &connectorServer{t: t, handler: mux, commands: commands, accountID: accountID, db: db}
}

func (s *connectorServer) do(req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	s.handler.ServeHTTP(rec, req)
	return rec
}

func (s *connectorServer) register() string {
	s.t.Helper()
	body := `{"client_name":"Claude","redirect_uris":["` + flowRedirectURI + `"]}`
	rec := s.do(httptest.NewRequest(http.MethodPost, "/oauth/register", strings.NewReader(body)))
	if rec.Code != http.StatusCreated {
		s.t.Fatalf("register = %d %s", rec.Code, rec.Body)
	}
	var out struct {
		ClientID string `json:"client_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		s.t.Fatal(err)
	}
	return out.ClientID
}

func flowChallenge() string {
	sum := sha256.Sum256([]byte(flowVerifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func authorizationQuery(clientID, scope string) url.Values {
	return url.Values{
		"response_type":         {"code"},
		"client_id":             {clientID},
		"redirect_uri":          {flowRedirectURI},
		"scope":                 {scope},
		"state":                 {"st4te"},
		"code_challenge":        {flowChallenge()},
		"code_challenge_method": {"S256"},
	}
}

// approve runs the consent decision and returns the code from the client redirect.
func (s *connectorServer) approve(clientID, scope string) string {
	s.t.Helper()
	params := map[string]any{"approve": true}
	for key, values := range authorizationQuery(clientID, scope) {
		params[key] = values[0]
	}
	params["resource"] = ""
	payload, _ := json.Marshal(params)
	req := httptest.NewRequest(http.MethodPost, "/oauth/consent", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	rec := s.do(req)
	if rec.Code != http.StatusOK {
		s.t.Fatalf("consent = %d %s", rec.Code, rec.Body)
	}
	var out struct {
		RedirectTo string `json:"redirect_to"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		s.t.Fatal(err)
	}
	target, err := url.Parse(out.RedirectTo)
	if err != nil {
		s.t.Fatal(err)
	}
	if target.Query().Get("state") != "st4te" || target.Query().Get("iss") != flowBaseURL {
		s.t.Fatalf("redirect %q lacks state or iss", out.RedirectTo)
	}
	return target.Query().Get("code")
}

type tokenBody struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
	Error        string `json:"error"`
}

func (s *connectorServer) token(form url.Values, basicClientID string) (*httptest.ResponseRecorder, tokenBody) {
	s.t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/oauth/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if basicClientID != "" {
		req.SetBasicAuth(basicClientID, "")
	}
	rec := s.do(req)
	var body tokenBody
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return rec, body
}

// connect registers a client and goes through consent and the code exchange.
func (s *connectorServer) connect(scope string) (string, tokenBody) {
	s.t.Helper()
	clientID := s.register()
	code := s.approve(clientID, scope)
	rec, body := s.token(url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {flowRedirectURI}, "code_verifier": {flowVerifier},
	}, clientID)
	if rec.Code != http.StatusOK {
		s.t.Fatalf("token = %d %s", rec.Code, rec.Body)
	}
	return clientID, body
}

// mcpCall posts one JSON-RPC request to /mcp and returns the decoded "result".
func (s *connectorServer) mcpCall(accessToken, method string, params any) map[string]any {
	s.t.Helper()
	payload, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Mcp-Protocol-Version", "2025-06-18")
	req.Header.Set("Authorization", "Bearer "+accessToken)
	rec := s.do(req)
	if rec.Code != http.StatusOK {
		s.t.Fatalf("%s = %d %s", method, rec.Code, rec.Body)
	}
	raw := rec.Body.String()
	// A streamable response may come as server-sent events; the message is its data line.
	if idx := strings.LastIndex(raw, "data: "); idx >= 0 {
		raw = strings.TrimSpace(strings.SplitN(raw[idx+len("data: "):], "\n", 2)[0])
	}
	var envelope struct {
		Result map[string]any `json:"result"`
		Error  any            `json:"error"`
	}
	if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
		s.t.Fatalf("decode %s response %q: %v", method, raw, err)
	}
	if envelope.Error != nil {
		s.t.Fatalf("%s returned a JSON-RPC error: %v", method, envelope.Error)
	}
	return envelope.Result
}

func TestConnectorAuthorizeForwardsToTheConsentPage(t *testing.T) {
	s := newConnectorServer(t)
	clientID := s.register()

	rec := s.do(httptest.NewRequest(http.MethodGet, "/oauth/authorize?"+authorizationQuery(clientID, "read").Encode(), nil))
	if rec.Code != http.StatusFound || !strings.HasPrefix(rec.Header().Get("Location"), flowFrontendURL+"/connect?") {
		t.Fatalf("valid request = %d %q, want a redirect to /connect", rec.Code, rec.Header().Get("Location"))
	}

	unknown := authorizationQuery(uuid.NewString(), "read")
	if rec := s.do(httptest.NewRequest(http.MethodGet, "/oauth/authorize?"+unknown.Encode(), nil)); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown client = %d, want an error page and no redirect", rec.Code)
	}

	badScope := authorizationQuery(clientID, "admin")
	rec = s.do(httptest.NewRequest(http.MethodGet, "/oauth/authorize?"+badScope.Encode(), nil))
	location, _ := url.Parse(rec.Header().Get("Location"))
	if rec.Code != http.StatusFound || location == nil || location.Query().Get("error") != "invalid_scope" || !strings.HasPrefix(location.String(), flowRedirectURI) {
		t.Fatalf("bad scope = %d %q, want an error redirect to the client", rec.Code, rec.Header().Get("Location"))
	}
}

// The consent endpoints use the session cookie, where 401 means "signed out"; an unknown
// client must not look like that.
func TestConnectorConsentAnswersAnUnknownClientWith400(t *testing.T) {
	s := newConnectorServer(t)
	rec := s.do(httptest.NewRequest(http.MethodGet, "/oauth/consent?"+authorizationQuery(uuid.NewString(), "read").Encode(), nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown client = %d, want 400", rec.Code)
	}

	clientID := s.register()
	rec = s.do(httptest.NewRequest(http.MethodGet, "/oauth/consent?"+authorizationQuery(clientID, "read write").Encode(), nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"redirect_host":"claude.ai"`) {
		t.Fatalf("consent details = %d %s", rec.Code, rec.Body)
	}
}

func TestConnectorTokenEndpoint(t *testing.T) {
	s := newConnectorServer(t)
	clientID := s.register()
	code := s.approve(clientID, "read")

	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {flowRedirectURI}, "code_verifier": {flowVerifier}}
	rec, body := s.token(form, clientID) // client_id through HTTP Basic
	if rec.Code != http.StatusOK || body.AccessToken == "" || body.Scope != "read" {
		t.Fatalf("exchange = %d %s", rec.Code, rec.Body)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", rec.Header().Get("Cache-Control"))
	}

	form.Set("client_id", clientID)
	rec, body = s.token(form, "")
	if rec.Code != http.StatusBadRequest || body.Error != "invalid_grant" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("redeeming twice = %d %s, want invalid_grant", rec.Code, rec.Body)
	}

	rec, body = s.token(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {"x"}, "client_id": {uuid.NewString()}}, "")
	if rec.Code != http.StatusUnauthorized || body.Error != "invalid_client" {
		t.Fatalf("unknown client = %d %s, want 401 invalid_client", rec.Code, rec.Body)
	}
}

func TestConnectorMCPTagsAsTheConnectedApp(t *testing.T) {
	s := newConnectorServer(t)
	txID := seedTransaction(t, s.db, s.accountID, "supermarket")
	_, tokens := s.connect("read write")

	initialized := s.mcpCall(tokens.AccessToken, "initialize", map[string]any{
		"protocolVersion": "2025-06-18",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "test", "version": "1"},
	})
	if info, _ := initialized["serverInfo"].(map[string]any); info["name"] != "ta11y" {
		t.Fatalf("initialize = %v", initialized)
	}

	result := s.mcpCall(tokens.AccessToken, "tools/call", map[string]any{
		"name":      "tag_transactions",
		"arguments": map[string]any{"ids": []string{txID.String()}, "tag": "groceries"},
	})
	if result["isError"] == true {
		t.Fatalf("tag_transactions = %v", result)
	}

	tx, err := storage.NewSQLXCashflowStore(s.db).GetTransaction(t.Context(), s.accountID, txID)
	if err != nil {
		t.Fatal(err)
	}
	if tx.Tag != "groceries" || tx.TagSource != cashflow.TagSourceConnector || tx.TagSourceClientName == nil || *tx.TagSourceClientName != "Claude" {
		t.Fatalf("transaction = tag %q source %q client %v", tx.Tag, tx.TagSource, tx.TagSourceClientName)
	}
}

func TestConnectorMCPRefusesWritesWithAReadToken(t *testing.T) {
	s := newConnectorServer(t)
	txID := seedTransaction(t, s.db, s.accountID, "supermarket")
	_, tokens := s.connect("read")

	result := s.mcpCall(tokens.AccessToken, "tools/call", map[string]any{
		"name":      "tag_transactions",
		"arguments": map[string]any{"ids": []string{txID.String()}, "tag": "groceries"},
	})
	if result["isError"] != true {
		t.Fatalf("a read token tagged: %v", result)
	}
	read := s.mcpCall(tokens.AccessToken, "tools/call", map[string]any{"name": "list_tags", "arguments": map[string]any{}})
	if read["isError"] == true {
		t.Fatalf("list_tags with a read token = %v", read)
	}
}

func TestConnectorPortfolioToolsWorkWithAReadToken(t *testing.T) {
	s := newConnectorServer(t)
	ctx := context.Background()
	store := storage.NewSQLXPortfolioStore(s.db)
	if err := store.CreateAccount(ctx, portfolio.NewAccount(s.accountID)); err != nil {
		t.Fatalf("portfolio account: %v", err)
	}
	isin := "XS0000000002"
	unlinked := &portfolio.Position{ID: uuid.New(), AccountID: s.accountID, ISIN: &isin, OpenDate: time.Now().UTC(), Quantity: 1, CostBasis: money.Price(80 * money.Scale)}
	if err := store.CreateMany(ctx, []*portfolio.Position{unlinked}); err != nil {
		t.Fatalf("position: %v", err)
	}
	_, tokens := s.connect("read")

	for name, arguments := range map[string]map[string]any{
		"get_portfolio_overview":        {},
		"list_positions":                {"include_closed": true},
		"get_position_return":           {"position_id": unlinked.ID.String()},
		"get_portfolio_development":     {"interval": "month"},
		"search_portfolio_transactions": {"type": "DIVIDEND"},
	} {
		result := s.mcpCall(tokens.AccessToken, "tools/call", map[string]any{"name": name, "arguments": arguments})
		if result["isError"] == true {
			t.Fatalf("%s with a read token = %v", name, result)
		}
	}

	listed := s.mcpCall(tokens.AccessToken, "tools/call", map[string]any{"name": "list_positions", "arguments": map[string]any{}})
	structured, _ := listed["structuredContent"].(map[string]any)
	positions, _ := structured["positions"].([]any)
	if len(positions) != 1 {
		t.Fatalf("list_positions = %v, want the unlinked position", listed)
	}
	position := positions[0].(map[string]any)
	if position["unlinked"] != true || position["cost_basis"] != "80.00" || position["market_value"] != nil {
		t.Fatalf("unlinked position = %v, want flagged, with its cost basis and no value", position)
	}
}

func TestConnectorConnectedAppsListAndDisconnect(t *testing.T) {
	s := newConnectorServer(t)
	_, tokens := s.connect("read")

	rec := s.do(httptest.NewRequest(http.MethodGet, "/connected-apps", nil))
	var listed struct {
		Data []struct {
			ID         string `json:"id"`
			ClientName string `json:"client_name"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil || len(listed.Data) != 1 || listed.Data[0].ClientName != "Claude" {
		t.Fatalf("connected apps = %d %s", rec.Code, rec.Body)
	}

	if rec := s.do(httptest.NewRequest(http.MethodDelete, "/connected-apps/"+listed.Data[0].ID, nil)); rec.Code != http.StatusNoContent {
		t.Fatalf("disconnect = %d %s", rec.Code, rec.Body)
	}
	if rec := s.do(httptest.NewRequest(http.MethodDelete, "/connected-apps/"+listed.Data[0].ID, nil)); rec.Code != http.StatusNotFound {
		t.Fatalf("disconnecting twice = %d, want 404", rec.Code)
	}

	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer "+tokens.AccessToken)
	if rec := s.do(req); rec.Code != http.StatusUnauthorized {
		t.Fatalf("MCP after disconnect = %d, want 401", rec.Code)
	}
}

// Two refreshes racing with the same refresh token: one wins, the other is refused, and
// the connection survives.
func TestConnectorConcurrentRefreshesKeepTheConnection(t *testing.T) {
	s := newConnectorServer(t)
	clientID, tokens := s.connect("read")

	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		winners []*connector.IssuedTokens
	)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			issued, err := s.commands.Refresh(t.Context(), connector.RefreshExchange{RefreshToken: tokens.RefreshToken, ClientID: clientID})
			if err == nil {
				mu.Lock()
				winners = append(winners, issued)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if len(winners) != 1 {
		t.Fatalf("%d refreshes succeeded, want exactly one", len(winners))
	}
	if _, err := s.commands.Refresh(t.Context(), connector.RefreshExchange{RefreshToken: winners[0].RefreshToken, ClientID: clientID}); err != nil {
		t.Fatalf("the winner's refresh token no longer works: %v", err)
	}
}
