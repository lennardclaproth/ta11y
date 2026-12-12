import { apiGet, apiPostEmpty, ApiError } from '$lib/api/client';
import { apiBaseUrl, DEMO_ACCOUNT_ID, useMocks } from '$lib/api/config';
import { delay } from './_mock';
import { legalPages } from '$lib/legal/operator';

/** The signed-in account, as `GET /auth/me` returns it. */
export interface Session {
	id: string;
	email: string;
	/** Gates the admin-only screens. The API enforces it too. */
	admin: boolean;
}

/** The identity providers the API is configured with, from `GET /auth/providers`. */
export interface ProvidersResponse {
	providers: string[];
}

const mockSession: Session = {
	id: DEMO_ACCOUNT_ID,
	email: 'demo@example.com',
	admin: true
};

/**
 * `GET /auth/me` — the signed-in account, or null when there is no live session.
 *
 * A 401 is the ordinary "not signed in" answer rather than a failure, so it resolves to
 * null; anything else propagates, because a broken API should not look like a signed-out
 * user.
 */
export async function getSession(): Promise<Session | null> {
	if (useMocks) {
		await delay();
		return mockSession;
	}
	try {
		return await apiGet<Session>('/auth/me');
	} catch (error) {
		if (error instanceof ApiError && error.status === 401) return null;
		throw error;
	}
}

/** `GET /auth/providers` — the provider slugs the sign-in page renders a button for. */
export async function listProviders(): Promise<string[]> {
	if (useMocks) {
		await delay();
		return ['google'];
	}
	const res = await apiGet<ProvidersResponse>('/auth/providers');
	return res.providers ?? [];
}

/** `POST /auth/logout` — revokes the session and clears the cookie. */
export async function logout(): Promise<void> {
	if (useMocks) {
		await delay();
		return;
	}
	await apiPostEmpty('/auth/logout');
}

/**
 * The URL that starts a sign-in. It is a full page navigation rather than a fetch: the
 * flow is a redirect to the identity provider and back, which XHR cannot follow.
 */
export function loginUrl(provider: string): string {
	return `${apiBaseUrl}/auth/${encodeURIComponent(provider)}/login`;
}

const returnPathKey = 'ta11y.signInReturnPath';

/**
 * How long a remembered return page stays valid. A sign-in takes a minute at most; a page
 * left behind by an abandoned attempt must not hijack a later sign-in in the same tab.
 */
const returnPathMaxAgeMs = 10 * 60 * 1000;

/**
 * Remembers the page to come back to once signed in. The API always lands a fresh sign-in
 * on the app's root (it carries no return address), so the app keeps it itself.
 */
export function rememberReturnPath(path: string): void {
	if (typeof window === 'undefined') return;
	sessionStorage.setItem(returnPathKey, JSON.stringify({ path, at: Date.now() }));
}

/**
 * The remembered return page, handed out once and checked again on the way out. One
 * remembered longer ago than returnPathMaxAgeMs is dropped.
 */
export function takeReturnPath(): string | null {
	if (typeof window === 'undefined') return null;
	const stored = sessionStorage.getItem(returnPathKey);
	sessionStorage.removeItem(returnPathKey);
	if (!stored) return null;
	try {
		const { path, at } = JSON.parse(stored) as { path?: unknown; at?: unknown };
		if (typeof path !== 'string' || typeof at !== 'number') return null;
		if (Date.now() - at > returnPathMaxAgeMs) return null;
		return returnPath(path);
	} catch {
		return null;
	}
}

/**
 * The in-app path a sign-in should return to, from the sign-in page's `redirect` parameter.
 * The value is resolved by the URL parser and taken only when it stays on this origin, so
 * the parameter can never send someone off the app. Whitespace, control characters and
 * backslashes are refused in the path first: the parser drops tabs and newlines and reads
 * `\` as `/`, which would turn `/<tab>/host` into `//host`. The query and fragment are
 * left alone -- a client's `state` may carry a raw backslash -- since they cannot change
 * the origin.
 */
export function returnPath(raw: string | null): string | null {
	if (typeof window === 'undefined' || !raw || !raw.startsWith('/')) return null;
	const path = raw.split(/[?#]/, 1)[0];
	if ([...path].some((c) => c <= ' ' || c === '\u007f' || c === '\\')) return null;
	let url: URL;
	try {
		url = new URL(raw, window.location.origin);
	} catch {
		return null;
	}
	// Dot segments are resolved by the parser, so `/..//host` comes out as `//host`: a
	// protocol-relative URL, refused like any other way off the app.
	if (url.origin !== window.location.origin || url.pathname.startsWith('//')) return null;
	if (url.pathname === '/login') return null;
	return url.pathname + url.search + url.hash;
}

/**
 * Pages anyone may read without a session: the landing page and the legal pages. They render
 * at once whatever the session, and a 401 on them never sends the visitor to sign in.
 */
export const publicPaths: readonly string[] = ['/', ...legalPages.map((p) => p.href)];

export function isPublicPath(pathname: string): boolean {
	return publicPaths.includes(pathname);
}

/** The sign-in page, carrying the current page to come back to after signing in. */
export function signInHref(): string {
	if (typeof window === 'undefined') return '/login';
	const here = window.location.pathname + window.location.search;
	return here === '/' ? '/login' : `/login?redirect=${encodeURIComponent(here)}`;
}

/** Human-readable text for the `error` code the callback redirects back with. */
export function signInErrorMessage(code: string | null): string | null {
	if (!code) return null;
	switch (code) {
		case 'not_allowed':
			return 'That account is not permitted to sign in to this application.';
		case 'email_unverified':
			return 'Your identity provider has not verified that email address.';
		case 'email_missing':
			return 'Your identity provider did not share an email address.';
		case 'flow_expired':
			return 'That sign-in attempt took too long. Please try again.';
		case 'flow_missing':
		case 'flow_invalid':
			return 'That sign-in attempt could not be verified. Please try again.';
		case 'unknown_provider':
			return 'That sign-in method is not available.';
		case 'provider_error':
			return 'Your identity provider declined the sign-in.';
		default:
			return 'Sign-in failed. Please try again.';
	}
}

/** Display name for a provider slug. */
export function providerLabel(provider: string): string {
	switch (provider) {
		case 'google':
			return 'Google';
		case 'entra':
		case 'entra-id':
			return 'Microsoft';
		default:
			return provider.charAt(0).toUpperCase() + provider.slice(1);
	}
}
