<script lang="ts">
	// The consent screen of the MCP connector [039]. An AI app sent the person to the API's
	// /oauth/authorize, which checked the request and forwarded it here; the root layout has
	// already made sure someone is signed in. Allow and Deny post the same request back with
	// the decision, the API checks it again, and the browser goes where the API says: back to
	// the app, with a code or with the refusal.
	import { onMount } from 'svelte';
	import { page } from '$app/state';

	import Button from '$lib/components/atoms/button/Button.svelte';
	import Panel from '$lib/components/atoms/panel/Panel.svelte';
	import Spinner from '$lib/components/atoms/spinner/Spinner.svelte';
	import Heading from '$lib/components/atoms/typography/Heading.svelte';
	import Text from '$lib/components/atoms/typography/Text.svelte';
	import NoticeBand from '$lib/components/molecules/notice-band/NoticeBand.svelte';
	import { ApiError } from '$lib/api/client';
	import { authorizationParams, decideConsent, getConsentDetails } from '$lib/services/connector';
	import { accountStore } from '$lib/stores/account.svelte';
	import type { ConsentDetails } from '$lib/api/types';

	const params = authorizationParams(page.url.searchParams);

	let details = $state<ConsentDetails | null>(null);
	let loadError = $state<string | null>(null);
	let deciding = $state<'allow' | 'deny' | null>(null);
	let decideError = $state<string | null>(null);

	const canWrite = $derived(details?.scopes.includes('write') ?? false);

	/** The API's own words for a refused request, when it gave any. */
	function reason(error: unknown): string | null {
		if (!(error instanceof ApiError) || !error.body || typeof error.body !== 'object') return null;
		const body = error.body as Record<string, unknown>;
		const text = body.error_description ?? body.error;
		return typeof text === 'string' ? text : null;
	}

	// The request is read from the URL once, so it is checked once.
	onMount(() => {
		getConsentDetails(params)
			.then((resolved) => {
				details = resolved;
			})
			.catch((error: unknown) => {
				loadError =
					reason(error) ??
					'The connection request could not be checked. Start it again from the app.';
			});
	});

	async function decide(approve: boolean) {
		if (deciding) return;
		deciding = approve ? 'allow' : 'deny';
		decideError = null;
		try {
			window.location.assign(await decideConsent(params, approve));
		} catch (error) {
			decideError = reason(error) ?? 'Your answer could not be sent. Try again.';
			deciding = null;
		}
	}
</script>

<svelte:head><title>Connect an app · ta11y</title></svelte:head>

<main class="flex min-h-screen items-center justify-center px-6 py-16">
	<Panel class="w-full max-w-md" padding="lg">
		{#if loadError}
			<Heading level="h1" size="xl">This request can't be used</Heading>
			<NoticeBand
				intent="error"
				surface="inset"
				gutter="none"
				class="mt-6"
				title="Nothing was connected"
			>
				{loadError}
			</NoticeBand>
		{:else if !details}
			<div class="flex items-center gap-2 text-sm text-slate-600" aria-busy="true">
				<Spinner size="sm" />
				Checking the request…
			</div>
		{:else}
			<Heading level="h1" size="xl" class="break-words">Connect {details.client_name}?</Heading>
			<Text class="mt-2 block text-sm leading-relaxed text-slate-600">
				<strong class="font-medium text-slate-800">{details.client_name}</strong> wants to use your
				ta11y cashflow as <strong class="font-medium text-slate-800">{accountStore.email}</strong>.
			</Text>

			<!-- The name above is whatever the app registered itself with; the address it sends
			     the result to is the one thing it cannot fake, so it stands on its own. -->
			<div class="mt-4 rounded-md border border-slate-200 bg-slate-50 px-4 py-3">
				<Text class="block text-xs font-medium tracking-wide text-slate-500 uppercase">
					Sends you back to
				</Text>
				<Text class="mt-1 block font-mono text-base font-semibold break-all text-slate-900">
					{details.redirect_host}
				</Text>
				<Text class="mt-1 block text-xs leading-relaxed text-slate-600">
					The app chooses its own name. Only allow this if you started connecting it on this
					site.
				</Text>
			</div>

			<Heading level="h2" size="sm" class="mt-6">It will be able to</Heading>
			<ul class="mt-2 list-disc space-y-1 pl-5 text-sm text-slate-700">
				<li>Read your cashflow transactions, tags, ignore rules and cashflow totals</li>
				{#if canWrite}
					<li>
						Tag transactions, mark them ignored, set their goal purpose and create ignore rules.
						Changes apply straight away; tags it sets are marked as set by this app.
					</li>
				{/if}
			</ul>
			<Text class="mt-3 block text-xs leading-relaxed text-slate-500">
				It can't see your portfolio or assets, delete or import anything. You can disconnect it at
				any time under Connected apps in your account menu.
			</Text>

			{#if decideError}
				<NoticeBand
					intent="error"
					surface="inset"
					gutter="none"
					class="mt-6"
					title="Nothing was sent"
				>
					{decideError}
				</NoticeBand>
			{/if}

			<div class="mt-8 flex justify-end gap-3">
				<Button
					variant="outline"
					intent="secondary"
					disabled={deciding === 'allow'}
					loading={deciding === 'deny'}
					onclick={() => void decide(false)}
				>
					Deny
				</Button>
				<Button
					variant="solid"
					intent="primary"
					disabled={deciding === 'deny'}
					loading={deciding === 'allow'}
					onclick={() => void decide(true)}
				>
					Allow
				</Button>
			</div>
		{/if}
	</Panel>
</main>
