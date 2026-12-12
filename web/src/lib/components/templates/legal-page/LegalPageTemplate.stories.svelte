<script module lang="ts">
	import { defineMeta } from '@storybook/addon-svelte-csf';
	import LegalPageTemplate from './LegalPageTemplate.svelte';

	const { Story } = defineMeta({
		title: 'Templates/LegalPageTemplate',
		component: LegalPageTemplate,
		tags: ['autodocs'],
		parameters: { layout: 'fullscreen' }
	});
</script>

<Story name="Draft" asChild>
	<LegalPageTemplate title="Privacy statement" updated="11 December 2026" draft>
		<p>What ta11y keeps about you, why, and for how long.</p>
		<h2>What ta11y stores</h2>
		<ul>
			<li><strong>Your account.</strong> An account id and your email address.</li>
			<li><strong>Your ledger.</strong> The transactions you import.</li>
		</ul>
	</LegalPageTemplate>
</Story>

<Story name="Reviewed" asChild>
	<LegalPageTemplate title="Terms of use" updated="11 December 2026">
		<p>The rules for using ta11y.</p>
	</LegalPageTemplate>
</Story>
