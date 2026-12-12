// Package connector serves the OAuth 2.1 authorization server behind the MCP connector:
// metadata discovery, dynamic client registration, the authorization and token
// endpoints, the consent API the web app's consent screen calls, and the connected-apps
// list the person revokes clients from.
package connector

import (
	"errors"
	"net/url"
	"strings"

	"github.com/lennardclaproth/ta11y/internal/connector"
)

// Endpoints are the public URLs of the authorization server and the MCP resource, all
// derived from the API's public base URL.
type Endpoints struct {
	// Issuer identifies this authorization server; it is the API's public base URL.
	Issuer string
	// Resource is the MCP endpoint, the only audience tokens are issued for.
	Resource string
	// ResourceMetadata is where the MCP endpoint's protected-resource metadata lives
	// (RFC 9728): the well-known path inserted between the host and the resource path.
	ResourceMetadata string
	Authorization    string
	Token            string
	Registration     string
	Revocation       string
}

// NewEndpoints derives every connector URL from the API's public base URL, e.g.
// "https://ta11y.example.com/api".
func NewEndpoints(baseURL string) (Endpoints, error) {
	base, err := url.Parse(strings.TrimRight(baseURL, "/"))
	if err != nil || base.Host == "" {
		return Endpoints{}, errors.New("connector: public base URL must be an absolute URL")
	}
	issuer := base.String()
	resource := issuer + MCPPath
	origin := base.Scheme + "://" + base.Host
	return Endpoints{
		Issuer:           issuer,
		Resource:         resource,
		ResourceMetadata: origin + ProtectedResourceMetadataPath + base.Path + MCPPath,
		Authorization:    issuer + "/oauth/authorize",
		Token:            issuer + "/oauth/token",
		Registration:     issuer + "/oauth/register",
		Revocation:       issuer + "/oauth/revoke",
	}, nil
}

const (
	// MCPPath is where the MCP endpoint is mounted on the API.
	MCPPath = "/mcp"
	// ProtectedResourceMetadataPath is the RFC 9728 well-known path.
	ProtectedResourceMetadataPath = "/.well-known/oauth-protected-resource"
	// AuthorizationServerMetadataPath is the RFC 8414 well-known path.
	AuthorizationServerMetadataPath = "/.well-known/oauth-authorization-server"
	// OpenIDConfigurationPath is probed by clients that look for OpenID Connect
	// discovery first; it serves the same authorization server metadata.
	OpenIDConfigurationPath = "/.well-known/openid-configuration"
)

// scopeStrings lists every supported scope for metadata documents.
func scopeStrings() []string {
	return connector.Scopes(connector.SupportedScopes).Strings()
}
