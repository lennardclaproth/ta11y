/** A scope an AI app can be granted over MCP [039]. `write` always comes with `read`. */
export type ConnectorScope = 'read' | 'write';

/**
 * The OAuth authorization request a connecting app started, as the API forwards it to the
 * consent page. Mirrors `connector.AuthorizationRequestParams`; the page sends it back
 * unchanged with the decision, and the API checks it again.
 */
export interface AuthorizationRequestParams {
	response_type: string;
	client_id: string;
	redirect_uri: string;
	scope: string;
	state: string;
	code_challenge: string;
	code_challenge_method: string;
	resource: string;
}

/** `GET /oauth/consent` — mirrors `connector.ConsentDetailsResponse`. */
export interface ConsentDetails {
	client_id: string;
	/** The name the app registered itself with; it is not verified. */
	client_name: string;
	/** Where the app receives the result, the one thing about it that is checked. */
	redirect_host: string;
	scopes: ConnectorScope[];
}

/** `POST /oauth/consent` request — mirrors `connector.ConsentDecisionRequest`. */
export interface ConsentDecisionRequest extends AuthorizationRequestParams {
	approve: boolean;
}

/** `POST /oauth/consent` response: where to send the browser next. */
export interface ConsentDecisionResponse {
	redirect_to: string;
}

/** One AI app connected to the account. Mirrors `connector.ConnectedAppResponse`. */
export interface ConnectedApp {
	id: string;
	client_id: string;
	client_name: string;
	scopes: ConnectorScope[];
	/** RFC3339. */
	created_at: string;
	/** RFC3339, null until the app first used its access. Updated at most hourly. */
	last_used_at: string | null;
}

/** `GET /connected-apps` — mirrors `connector.ConnectedAppsResponse`. */
export interface ConnectedAppsResponse {
	data: ConnectedApp[];
}
