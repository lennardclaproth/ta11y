package connector

import (
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"github.com/lennardclaproth/ta11y/internal/connector"
	httpx "github.com/lennardclaproth/ta11y/transport/http"
)

// AuthorizationServerMetadataResponse is the authorization server metadata (RFC 8414).
type AuthorizationServerMetadataResponse struct {
	Issuer                            string   `json:"issuer"`
	AuthorizationEndpoint             string   `json:"authorization_endpoint"`
	TokenEndpoint                     string   `json:"token_endpoint"`
	RegistrationEndpoint              string   `json:"registration_endpoint"`
	RevocationEndpoint                string   `json:"revocation_endpoint"`
	ScopesSupported                   []string `json:"scopes_supported"`
	ResponseTypesSupported            []string `json:"response_types_supported"`
	ResponseModesSupported            []string `json:"response_modes_supported"`
	GrantTypesSupported               []string `json:"grant_types_supported"`
	TokenEndpointAuthMethodsSupported []string `json:"token_endpoint_auth_methods_supported"`
	RevocationEndpointAuthMethods     []string `json:"revocation_endpoint_auth_methods_supported"`
	CodeChallengeMethodsSupported     []string `json:"code_challenge_methods_supported"`
	AuthorizationResponseIssSupported bool     `json:"authorization_response_iss_parameter_supported"`
}

// AuthorizationServerMetadata serves the authorization server metadata. It is
// registered under the RFC 8414 path and the OpenID discovery path, each with and
// without the issuer's path appended, because clients probe all of them.
//
// @Summary     OAuth authorization server metadata
// @Description RFC 8414 metadata for the MCP connector's authorization server.
// @Tags        connector
// @Produce     application/json
// @Success     200 {object} AuthorizationServerMetadataResponse
// @Router      /.well-known/oauth-authorization-server [get]
func AuthorizationServerMetadata(endpoints Endpoints) http.Handler {
	metadata := AuthorizationServerMetadataResponse{
		Issuer:                            endpoints.Issuer,
		AuthorizationEndpoint:             endpoints.Authorization,
		TokenEndpoint:                     endpoints.Token,
		RegistrationEndpoint:              endpoints.Registration,
		RevocationEndpoint:                endpoints.Revocation,
		ScopesSupported:                   scopeStrings(),
		ResponseTypesSupported:            []string{"code"},
		ResponseModesSupported:            []string{"query"},
		GrantTypesSupported:               connector.SupportedGrantTypes,
		TokenEndpointAuthMethodsSupported: []string{connector.TokenEndpointAuthNone},
		RevocationEndpointAuthMethods:     []string{connector.TokenEndpointAuthNone},
		CodeChallengeMethodsSupported:     []string{"S256"},
		AuthorizationResponseIssSupported: true,
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = httpx.JSONEncode(w, http.StatusOK, metadata)
	})
}

// ProtectedResourceMetadata serves the MCP endpoint's protected-resource metadata
// (RFC 9728), naming this server as its authorization server. The 401 from /mcp points
// clients here.
//
// @Summary     MCP protected resource metadata
// @Description RFC 9728 metadata for the MCP endpoint.
// @Tags        connector
// @Produce     application/json
// @Success     200 {object} map[string]any
// @Router      /.well-known/oauth-protected-resource [get]
func ProtectedResourceMetadata(endpoints Endpoints) http.Handler {
	return auth.ProtectedResourceMetadataHandler(&oauthex.ProtectedResourceMetadata{
		Resource:               endpoints.Resource,
		AuthorizationServers:   []string{endpoints.Issuer},
		ScopesSupported:        scopeStrings(),
		BearerMethodsSupported: []string{"header"},
		ResourceName:           "ta11y",
	})
}
