<script module lang="ts">
	import { defineMeta } from '@storybook/addon-svelte-csf';
	import LegalLinks from './LegalLinks.svelte';

	const { Story } = defineMeta({
		title: 'Molecules/LegalLinks',
		component: LegalLinks,
		tags: ['autodocs']
	});
</script>

<Story name="Default" />
