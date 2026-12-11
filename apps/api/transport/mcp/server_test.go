package mcp

import (
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/auth"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lennardclaproth/ta11y/internal/cashflow"
	"github.com/lennardclaproth/ta11y/internal/connector"
	"github.com/lennardclaproth/ta11y/internal/logging"
)

func TestMissingTokenPointsAtResourceMetadata(t *testing.T) {
	const metadataURL = "https://ta11y.example.com/.well-known/oauth-protected-resource/api/mcp"
	handler := NewHandler(logging.NewSlogLogger(slog.LevelError), Deps{}, "test", metadataURL)

	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if got := rec.Header().Get("WWW-Authenticate"); !strings.Contains(got, `resource_metadata="`+metadataURL+`"`) {
		t.Fatalf("WWW-Authenticate = %q, want resource_metadata pointing at %s", got, metadataURL)
	}
}

func requestWith(access *connector.Access) *sdk.CallToolRequest {
	return &sdk.CallToolRequest{Extra: &sdk.RequestExtra{TokenInfo: &auth.TokenInfo{Extra: map[string]any{accessKey: access}}}}
}

func TestRequireScope(t *testing.T) {
	readOnly := &connector.Access{AccountID: uuid.New(), Scopes: connector.Scopes{connector.ScopeRead}}
	if _, err := requireScope(requestWith(readOnly), connector.ScopeRead); err != nil {
		t.Fatalf("read with read scope: %v", err)
	}
	if _, err := requireScope(requestWith(readOnly), connector.ScopeWrite); !errors.Is(err, errWriteScope) {
		t.Fatalf("write with read scope: err = %v, want errWriteScope", err)
	}
	if _, err := requireScope(&sdk.CallToolRequest{}, connector.ScopeRead); !errors.Is(err, errNoAccess) {
		t.Fatalf("no token: err = %v, want errNoAccess", err)
	}
}

func TestFilterIsScopedToTheTokensAccount(t *testing.T) {
	account := uuid.New()
	filters, err := TransactionFilter{Untagged: true, TagSource: "connector", Direction: "out", From: "2026-01-01"}.toFilters(account)
	if err != nil {
		t.Fatalf("toFilters: %v", err)
	}
	if filters.AccountID != account {
		t.Fatalf("AccountID = %s, want the token's account", filters.AccountID)
	}
	if filters.Untagged == nil || !*filters.Untagged {
		t.Fatal("untagged was not carried over")
	}
	if filters.TagSource == nil || *filters.TagSource != cashflow.TagSourceConnector {
		t.Fatal("tag_source was not carried over")
	}
	if _, err := (TransactionFilter{Direction: "sideways"}).toFilters(account); err == nil {
		t.Fatal("an invalid direction must be refused")
	}
}

func TestParseIDs(t *testing.T) {
	if _, err := parseIDs(nil); err == nil {
		t.Fatal("no ids must be refused")
	}
	if _, err := parseIDs([]string{"nope"}); err == nil {
		t.Fatal("a malformed id must be refused")
	}
	id := uuid.New()
	got, err := parseIDs([]string{id.String(), " " + id.String()})
	if err != nil || len(got) != 1 || got[0] != id {
		t.Fatalf("parseIDs = %v, %v; want the repeated id once", got, err)
	}
}
