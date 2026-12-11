package connector

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"
)

const (
	maxClientNameLength = 200
	maxRedirectURIs     = 10
	// maxRedirectURILength bounds one registered redirect URI, so open registration
	// cannot be used to store arbitrary amounts of data.
	maxRedirectURILength = 2048
	defaultClientName    = "Unnamed client"

	// codeChallengeMethodS256 is the only PKCE method accepted; "plain" offers no
	// protection against an intercepted code.
	codeChallengeMethodS256 = "S256"
	// TokenEndpointAuthNone is the only client authentication offered: every client is
	// public, as an AI app running in a browser or on a laptop cannot keep a secret.
	TokenEndpointAuthNone = "none"

	grantTypeAuthorizationCode = "authorization_code"
	grantTypeRefreshToken      = "refresh_token"
	responseTypeCode           = "code"
)

// SupportedGrantTypes lists the grant types a client may register and use.
var SupportedGrantTypes = []string{grantTypeAuthorizationCode, grantTypeRefreshToken}

// ClientRegistration is a dynamic client registration request (RFC 7591).
type ClientRegistration struct {
	Name                    string
	RedirectURIs            []string
	GrantTypes              []string
	ResponseTypes           []string
	TokenEndpointAuthMethod string
}

// validate normalises the registration and refuses anything this server cannot honour.
func (r ClientRegistration) validate() (name string, redirectURIs []string, err error) {
	if len(r.RedirectURIs) == 0 {
		return "", nil, fmt.Errorf("%w: at least one redirect_uri is required", ErrInvalidRedirectURI)
	}
	if len(r.RedirectURIs) > maxRedirectURIs {
		return "", nil, fmt.Errorf("%w: at most %d redirect_uris are accepted", ErrInvalidRedirectURI, maxRedirectURIs)
	}
	for _, raw := range r.RedirectURIs {
		if err := validateRedirectURI(raw); err != nil {
			return "", nil, err
		}
	}
	if method := strings.TrimSpace(r.TokenEndpointAuthMethod); method != "" && method != TokenEndpointAuthNone {
		return "", nil, fmt.Errorf("%w: only public clients (token_endpoint_auth_method none) are supported", ErrInvalidClientMetadata)
	}
	for _, grantType := range r.GrantTypes {
		if !slices.Contains(SupportedGrantTypes, grantType) {
			return "", nil, fmt.Errorf("%w: unsupported grant_type %q", ErrInvalidClientMetadata, grantType)
		}
	}
	for _, responseType := range r.ResponseTypes {
		if responseType != responseTypeCode {
			return "", nil, fmt.Errorf("%w: unsupported response_type %q", ErrInvalidClientMetadata, responseType)
		}
	}

	name = strings.TrimSpace(r.Name)
	if name == "" {
		name = defaultClientName
	}
	if len([]rune(name)) > maxClientNameLength {
		return "", nil, fmt.Errorf("%w: client_name must be at most %d characters", ErrInvalidClientMetadata, maxClientNameLength)
	}
	return name, slices.Clone(r.RedirectURIs), nil
}

// validateRedirectURI accepts https URLs, and http only on a loopback address for
// native clients such as Claude Code (RFC 8252). A fragment is never allowed, because
// the code would leak into it.
func validateRedirectURI(raw string) error {
	if len(raw) > maxRedirectURILength {
		return fmt.Errorf("%w: a redirect_uri may be at most %d bytes", ErrInvalidRedirectURI, maxRedirectURILength)
	}
	parsed, err := url.Parse(raw)
	if err != nil || !parsed.IsAbs() || parsed.Host == "" {
		return fmt.Errorf("%w: %q is not an absolute URL", ErrInvalidRedirectURI, raw)
	}
	if parsed.Fragment != "" || strings.Contains(raw, "#") {
		return fmt.Errorf("%w: %q must not contain a fragment", ErrInvalidRedirectURI, raw)
	}
	if parsed.User != nil {
		return fmt.Errorf("%w: %q must not carry credentials", ErrInvalidRedirectURI, raw)
	}
	switch strings.ToLower(parsed.Scheme) {
	case "https":
		return nil
	case "http":
		if isLoopbackHost(parsed.Hostname()) {
			return nil
		}
		return fmt.Errorf("%w: %q must use https unless it is a loopback address", ErrInvalidRedirectURI, raw)
	default:
		return fmt.Errorf("%w: %q must use https", ErrInvalidRedirectURI, raw)
	}
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// redirectURIMatches compares a presented redirect URI with a registered one. They must
// match exactly, except that a loopback redirect may use any port: a native client picks
// a free port each time it listens (RFC 8252 section 7.3).
func redirectURIMatches(registered, presented string) bool {
	if registered == presented {
		return true
	}
	reg, err := url.Parse(registered)
	if err != nil {
		return false
	}
	pre, err := url.Parse(presented)
	if err != nil {
		return false
	}
	if reg.Scheme != "http" || pre.Scheme != "http" || !isLoopbackHost(reg.Hostname()) {
		return false
	}
	return strings.EqualFold(reg.Hostname(), pre.Hostname()) &&
		reg.Path == pre.Path &&
		reg.RawQuery == pre.RawQuery &&
		pre.Fragment == ""
}

// AuthorizationParams are the query parameters of an authorization request.
type AuthorizationParams struct {
	ResponseType        string
	ClientID            string
	RedirectURI         string
	Scope               string
	State               string
	CodeChallenge       string
	CodeChallengeMethod string
	Resource            string
}

// AuthorizationRequest is a validated authorization request: what the consent screen
// shows and what a code is bound to once the person allows it.
type AuthorizationRequest struct {
	Client *Client
	// RedirectURI is where the response goes: the request's redirect_uri, or the
	// client's only registered one when the request named none.
	RedirectURI string
	// RequestedRedirectURI is the redirect_uri as the request sent it, possibly empty.
	// The code is bound to it, not to RedirectURI.
	RequestedRedirectURI string
	Scopes               Scopes
	State                string
	CodeChallenge        string
	Resource             string
}

// validateRedirectTarget is the half of an authorization request that decides where an
// error may be sent. Until it passes, nothing may redirect: an unknown client or an
// unregistered redirect URI would make this server an open redirector.
func validateRedirectTarget(client *Client, redirectURI string) (string, error) {
	if redirectURI == "" {
		if len(client.RedirectURIs) == 1 {
			return client.RedirectURIs[0], nil
		}
		return "", fmt.Errorf("%w: redirect_uri is required", ErrInvalidRedirectURI)
	}
	for _, registered := range client.RedirectURIs {
		if redirectURIMatches(registered, redirectURI) {
			return redirectURI, nil
		}
	}
	return "", fmt.Errorf("%w: redirect_uri is not registered for this client", ErrInvalidRedirectURI)
}

// validateRequest checks the rest of an authorization request. Its errors are sent back
// to the client's redirect URI.
func validateRequest(params AuthorizationParams, resource string) (Scopes, error) {
	if params.ResponseType != responseTypeCode {
		return nil, fmt.Errorf("%w: response_type must be code", ErrUnsupportedResponseType)
	}
	if params.CodeChallenge == "" {
		return nil, fmt.Errorf("%w: code_challenge is required (PKCE)", ErrInvalidRequest)
	}
	if params.CodeChallengeMethod != codeChallengeMethodS256 {
		return nil, fmt.Errorf("%w: code_challenge_method must be S256", ErrInvalidRequest)
	}
	if len(params.CodeChallenge) < 43 || len(params.CodeChallenge) > 128 {
		return nil, fmt.Errorf("%w: code_challenge is malformed", ErrInvalidRequest)
	}
	if err := checkResource(params.Resource, resource); err != nil {
		return nil, err
	}
	return ParseScopes(params.Scope)
}

// checkResource accepts an absent resource indicator (RFC 8707) or one naming this
// server's MCP endpoint, so a token can never be minted for another audience.
func checkResource(presented, resource string) error {
	if presented == "" {
		return nil
	}
	if !sameResource(presented, resource) {
		return fmt.Errorf("%w: resource must be %s", ErrInvalidTarget, resource)
	}
	return nil
}

// sameResource compares resource indicators, ignoring a trailing slash.
func sameResource(a, b string) bool {
	return strings.TrimSuffix(a, "/") == strings.TrimSuffix(b, "/")
}

// verifyPKCE checks a code verifier against the S256 challenge it must hash to.
func verifyPKCE(verifier, challenge string) bool {
	if len(verifier) < 43 || len(verifier) > 128 {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	computed := base64.RawURLEncoding.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(computed), []byte(challenge)) == 1
}
