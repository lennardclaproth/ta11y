<script lang="ts">
	import LegalPageTemplate from '$lib/components/templates/legal-page/LegalPageTemplate.svelte';
	import { legalDraft, legalUpdated, operator } from '$lib/legal/operator';
</script>

<svelte:head><title>Contact · ta11y</title></svelte:head>

<LegalPageTemplate title="Contact" updated={legalUpdated} draft={legalDraft}>
	<p>
		ta11y is run by a private person. Write for questions, for access to or deletion of your data,
		or to report a problem.
	</p>

	<h2>Operator</h2>
	<p>
		<strong>{operator.name}</strong><br />
		{#if operator.address}{operator.address}<br />{/if}
		{operator.country}<br />
		<a href={`mailto:${operator.email}`}>{operator.email}</a>
	</p>

	<h2>Privacy requests</h2>
	<p>
		Ask for a copy, a correction or deletion of your data at the same address. Send it from the
		email address you sign in with, so the request can be matched to your account. You get an answer
		within a month. What ta11y keeps is in the <a href="/privacy">privacy statement</a>.
	</p>
</LegalPageTemplate>
