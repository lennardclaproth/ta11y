import { apiGet, apiSend } from '$lib/api/client';
import { useMocks } from '$lib/api/config';
import type {
	AuthorizationRequestParams,
	ConnectedApp,
	ConnectedAppsResponse,
	ConsentDecisionResponse,
	ConsentDetails
} from '$lib/api/types';
import { connectedApps, consentDetails } from '$lib/data/fixtures/connector';
import { clone, delay } from './_mock';

/** The authorization request parameters the consent page reads from its own URL. */
const authorizationKeys = [
	'response_type',
	'client_id',
	'redirect_uri',
	'scope',
	'state',
	'code_challenge',
	'code_challenge_method',
	'resource'
] as const satisfies readonly (keyof AuthorizationRequestParams)[];

/**
 * The authorization request the API forwarded to the consent page, taken from its URL.
 * Only the known parameters are kept: the API refuses anything else.
 */
export function authorizationParams(search: URLSearchParams): AuthorizationRequestParams {
	const params = {} as AuthorizationRequestParams;
	for (const key of authorizationKeys) {
		params[key] = search.get(key) ?? '';
	}
	return params;
}

/** `GET /oauth/consent` — who is asking to connect, and for what. */
export async function getConsentDetails(
	params: AuthorizationRequestParams
): Promise<ConsentDetails> {
	if (useMocks) {
		await delay();
		return clone(consentDetails);
	}
	return apiGet<ConsentDetails>('/oauth/consent', { ...params });
}

/**
 * `POST /oauth/consent` — allow or deny the connection. Either way the answer is where to
 * send the browser: back to the app, with a code or with the refusal.
 */
export async function decideConsent(
	params: AuthorizationRequestParams,
	approve: boolean
): Promise<string> {
	if (useMocks) {
		await delay();
		return '/settings/connected-apps';
	}
	const res = await apiSend<ConsentDecisionResponse>('POST', '/oauth/consent', {
		...params,
		approve
	});
	return res.redirect_to;
}

let mockApps: ConnectedApp[] = clone(connectedApps);

/** `GET /connected-apps` — the AI apps that currently have access. */
export async function listConnectedApps(): Promise<ConnectedApp[]> {
	if (useMocks) {
		await delay();
		return clone(mockApps);
	}
	const res = await apiGet<ConnectedAppsResponse>('/connected-apps');
	return res.data ?? [];
}

/** `DELETE /connected-apps/{id}` — end an app's access at once, refresh tokens included. */
export async function disconnectApp(id: string): Promise<void> {
	if (useMocks) {
		await delay();
		mockApps = mockApps.filter((app) => app.id !== id);
		return;
	}
	await apiSend<void>('DELETE', `/connected-apps/${encodeURIComponent(id)}`);
}
