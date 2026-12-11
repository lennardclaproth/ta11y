<script lang="ts">
	import './layout.css';
	import { page } from '$app/state';
	import favicon from '$lib/assets/favicon.svg';

	import Spinner from '$lib/components/atoms/spinner/Spinner.svelte';
	import { accountStore } from '$lib/stores/account.svelte';
	import { signInHref, takeReturnPath } from '$lib/services/auth';
	import { goto } from '$app/navigation';

	let { children } = $props();

	// The sign-in page renders without a session at all. The root is the public landing page
	// for a signed-out visitor and the way into the app for a signed-in one.
	const isSignInRoute = $derived(page.url.pathname === '/login');
	const isLandingRoute = $derived(page.url.pathname === '/');

	$effect(() => {
		if (isSignInRoute) return;
		void accountStore.ensureLoaded().then(() => {
			// Read where the visitor is now, not where they were when the session was asked for.
			const onLanding = window.location.pathname === '/';
			// A signed-out visitor is sent to sign in, and brought back here afterwards (the
			// consent page of a connecting AI app relies on that). `accountStore` also
			// redirects on a 401 from any later request, which covers a session lapsing.
			// On the landing page a signed-out visitor stays.
			if (accountStore.isEmpty) {
				if (!onLanding) window.location.assign(signInHref());
				return;
			}
			// A fresh sign-in lands on the root; go on to the page the sign-in was started
			// from, or into the app.
			if (accountStore.hasAccount) {
				const back = takeReturnPath() ?? (onLanding ? '/cashflow' : null);
				if (back && back !== page.url.pathname + page.url.search) {
					void goto(back, { replaceState: true });
				}
			}
		});
	});
</script>

<svelte:head><link rel="icon" href={favicon} /></svelte:head>

{#if isSignInRoute}
	{@render children()}
{:else if isLandingRoute && (accountStore.isEmpty || accountStore.failed)}
	<!-- The landing page needs no API, so an unreachable server does not hide it. A
	     signed-in visitor falls through to the spinner while being sent into the app. -->
	{@render children()}
{:else if isLandingRoute}
	<main class="flex min-h-screen items-center justify-center" aria-busy="true">
		<Spinner size="lg" class="text-slate-400" />
	</main>
{:else if accountStore.hasAccount}
	{@render children()}
{:else if accountStore.failed}
	<!-- An unreachable API is not the same as being signed out, so it says so rather than
	     bouncing the visitor to a sign-in page that will not load either. -->
	<main class="mx-auto w-full max-w-2xl px-6 py-16">
		<h1 class="text-2xl">Can't reach the server</h1>
		<p class="mt-3 text-sm leading-relaxed text-slate-600">
			ta11y couldn't load your session. Check your connection and reload the page.
		</p>
	</main>
{:else}
	<!-- Resolving the session, or redirecting to sign in. Nothing is rendered so the app
	     never flashes signed-in chrome at someone who is signed out. -->
	<main class="flex min-h-screen items-center justify-center" aria-busy="true">
		<Spinner size="lg" class="text-slate-400" />
	</main>
{/if}
