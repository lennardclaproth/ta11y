<script lang="ts">
	import LegalPageTemplate from '$lib/components/templates/legal-page/LegalPageTemplate.svelte';
	import { legalDraft, legalUpdated, operator } from '$lib/legal/operator';
</script>

<svelte:head><title>Terms of use · ta11y</title></svelte:head>

<LegalPageTemplate title="Terms of use" updated={legalUpdated} draft={legalDraft}>
	<p>
		These terms apply when you use ta11y, run by {operator.name} ("the operator"). By using ta11y you
		accept them. How your data is handled is in the <a href="/privacy">privacy statement</a>.
	</p>

	<h2>The service</h2>
	<p>
		ta11y is a personal ledger: it reads the statements you import and shows your cashflow,
		investments and net worth. It is invitation-only and offered free of charge, as it is, and it
		may change, pause or stop. The operator gives notice before ending it, so you can export your
		data.
	</p>

	<h2>Not financial advice</h2>
	<p>
		Nothing in ta11y is financial, investment, tax or legal advice. Figures such as returns, profit,
		worth and net worth are calculations for your own overview, not a recommendation to buy, sell or
		hold anything. Decide with your own judgement or a licensed adviser.
	</p>

	<h2>Figures can be wrong</h2>
	<p>
		ta11y's figures are only as good as what it is given. Market prices come from third-party
		providers and can be late, missing or wrong; when a price is missing ta11y uses the last one it
		has. A statement can be read incorrectly. Check anything that matters against your bank, broker
		or the source.
	</p>

	<h2>AI apps you connect</h2>
	<p>
		An AI app you connect acts on your instructions. Tags, purposes and ignore rules it sets are
		marked as set by that app; checking them is up to you. The operator is not responsible for what
		an AI app does or for its provider's terms.
	</p>

	<h2>Your part</h2>
	<ul>
		<li>You are 16 or older.</li>
		<li>Only import statements of accounts that are yours or that you may manage.</li>
		<li>Keep your sign-in account secure; what happens under your session counts as you.</li>
		<li>
			Do not try to reach other people's data, overload the service, or work around its limits.
		</li>
	</ul>
	<p>The operator may suspend an account that breaks these rules.</p>

	<h2>Liability</h2>
	<p>
		ta11y is provided without warranty. As far as the law allows, the operator is not liable for
		loss that follows from using ta11y or relying on its figures, including lost data, decisions
		made on its figures, or downtime. Keep your own statements; ta11y is not their archive. Nothing
		in these terms limits liability that the law does not allow to be limited.
	</p>

	<h2>Ending</h2>
	<p>
		You can stop at any time and ask for your account to be deleted. Before you do, you can export
		your data from <strong>Export and import data</strong> in the account menu.
	</p>

	<h2>Changes and law</h2>
	<p>
		The operator can change these terms; the date at the top says when they last did. Dutch law
		applies, and disputes go to the competent court in the Netherlands, unless the law of your
		country gives you a choice.
	</p>

	<h2>Contact</h2>
	<p>
		Questions about these terms go to <a href={`mailto:${operator.email}`}>{operator.email}</a>.
	</p>
</LegalPageTemplate>
