package connector

import "errors"

// The OAuth errors carry the RFC 6749 / RFC 7591 error code the transport answers with;
// the wrapped message is the error_description.
var (
	// ErrInvalidRequest is a malformed or incomplete OAuth request.
	ErrInvalidRequest = errors.New("invalid_request")
	// ErrInvalidClient is an unknown client id.
	ErrInvalidClient = errors.New("invalid_client")
	// ErrInvalidGrant is a code or refresh token that is unknown, used, expired,
	// revoked, or bound to another client, redirect URI or PKCE verifier.
	ErrInvalidGrant = errors.New("invalid_grant")
	// ErrInvalidScope is a scope this server does not offer, or wider than granted.
	ErrInvalidScope = errors.New("invalid_scope")
	// ErrInvalidTarget is a resource indicator other than this server's MCP endpoint.
	ErrInvalidTarget = errors.New("invalid_target")
	// ErrUnsupportedGrantType is a grant type other than authorization_code or
	// refresh_token.
	ErrUnsupportedGrantType = errors.New("unsupported_grant_type")
	// ErrUnsupportedResponseType is a response type other than code.
	ErrUnsupportedResponseType = errors.New("unsupported_response_type")
	// ErrInvalidRedirectURI is a redirect URI that is neither https nor a loopback http
	// address, or that was not registered for the client.
	ErrInvalidRedirectURI = errors.New("invalid_redirect_uri")
	// ErrInvalidClientMetadata is a registration request this server cannot honour.
	ErrInvalidClientMetadata = errors.New("invalid_client_metadata")

	// ErrTokenInvalid is an access token that does not (or no longer) authenticate:
	// unknown, expired, revoked, its grant revoked, or its account no longer admitted.
	ErrTokenInvalid = errors.New("access token is invalid")
	// ErrGrantNotFound is a connected app that does not exist in the caller's account.
	ErrGrantNotFound = errors.New("connected app not found")
)
