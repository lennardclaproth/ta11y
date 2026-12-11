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

<Story name="Landing page" args={{ signInHref: '/login' }} />
