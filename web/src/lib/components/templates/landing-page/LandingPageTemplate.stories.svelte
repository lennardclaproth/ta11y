<script module lang="ts">
	import { defineMeta } from '@storybook/addon-svelte-csf';
	import LandingPageTemplate from './LandingPageTemplate.svelte';

	const { Story } = defineMeta({
		title: 'Templates/LandingPageTemplate',
		component: LandingPageTemplate,
		tags: ['autodocs'],
		parameters: { layout: 'fullscreen' }
	});
</script>

<Story name="Signed out" args={{ signedIn: false }} />

<Story name="Signed in" args={{ signedIn: true }} />

<Story name="Resolving the session" args={{ resolving: true }} />
