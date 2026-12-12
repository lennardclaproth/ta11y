package connector

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/lennardclaproth/ta11y/internal/connector"
)

func TestNewEndpoints(t *testing.T) {
	endpoints, err := NewEndpoints("https://ta11y.example.com/api/")
	if err != nil {
		t.Fatal(err)
	}
	want := Endpoints{
		Issuer:           "https://ta11y.example.com/api",
		Resource:         "https://ta11y.example.com/api/mcp",
		ResourceMetadata: "https://ta11y.example.com/.well-known/oauth-protected-resource/api/mcp",
		Authorization:    "https://ta11y.example.com/api/oauth/authorize",
		Token:            "https://ta11y.example.com/api/oauth/token",
		Registration:     "https://ta11y.example.com/api/oauth/register",
		Revocation:       "https://ta11y.example.com/api/oauth/revoke",
	}
	if endpoints != want {
		t.Fatalf("endpoints = %+v\nwant %+v", endpoints, want)
	}

	root, err := NewEndpoints("http://localhost:6060")
	if err != nil {
		t.Fatal(err)
	}
	if root.ResourceMetadata != "http://localhost:6060/.well-known/oauth-protected-resource/mcp" {
		t.Fatalf("ResourceMetadata = %q", root.ResourceMetadata)
	}

	if _, err := NewEndpoints("/api"); err == nil {
		t.Fatal("a relative base URL must be refused")
	}
}

func TestToOAuthError(t *testing.T) {
	body, status, ok := toOAuthError(fmt.Errorf("%w: code_verifier does not match", connector.ErrInvalidGrant))
	if !ok || status != http.StatusBadRequest || body.Error != "invalid_grant" || body.ErrorDescription != "code_verifier does not match" {
		t.Fatalf("got %+v %d %v", body, status, ok)
	}
	body, status, ok = toOAuthError(fmt.Errorf("%w: unknown client_id", connector.ErrInvalidClient))
	if !ok || status != http.StatusUnauthorized || body.Error != "invalid_client" {
		t.Fatalf("got %+v %d %v", body, status, ok)
	}
	if _, status, ok := toOAuthError(fmt.Errorf("database down")); ok || status != http.StatusInternalServerError {
		t.Fatalf("an unexpected error must be a server_error, got %d %v", status, ok)
	}
}

func TestClientRedirectCarriesStateAndIssuer(t *testing.T) {
	req := &connector.AuthorizationRequest{RedirectURI: "https://claude.ai/cb?keep=1", State: "abc"}
	target, err := url.Parse(clientRedirect(req, Endpoints{Issuer: "https://ta11y.example.com/api"}, map[string]string{"code": "xyz"}))
	if err != nil {
		t.Fatal(err)
	}
	query := target.Query()
	if query.Get("code") != "xyz" || query.Get("state") != "abc" || query.Get("iss") != "https://ta11y.example.com/api" || query.Get("keep") != "1" {
		t.Fatalf("redirect query = %v", query)
	}
}
