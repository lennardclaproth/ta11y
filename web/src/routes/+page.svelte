<script lang="ts">
	import LandingPageTemplate from '$lib/components/templates/landing-page/LandingPageTemplate.svelte';
	import { accountStore } from '$lib/stores/account.svelte';
</script>

<svelte:head>
	<title>ta11y · Your cashflow, investments and net worth in one ledger</title>
	<meta
		name="description"
		content="Import the statements from your bank and broker. ta11y sorts the cashflow, rebuilds your investments and adds up everything you own."
	/>
</svelte:head>

<LandingPageTemplate signedIn={accountStore.hasAccount} resolving={!accountStore.loaded} />
