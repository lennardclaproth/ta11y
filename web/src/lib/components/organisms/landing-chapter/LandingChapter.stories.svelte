<script module lang="ts">
	import { defineMeta } from '@storybook/addon-svelte-csf';
	import LandingChapter from './LandingChapter.svelte';
	import type { LandingNote, LandingScreenshot } from './landing-chapter.types';

	const screenshot: LandingScreenshot = {
		wide: '/landing/portfolio.jpg',
		wideSize: { width: 2880, height: 1660 },
		narrow: '/landing/portfolio-phone.jpg',
		narrowSize: { width: 1170, height: 2532 },
		alt: 'The Portfolio page: market value, change in period and total profit, value against cost basis and allocation per position',
		caption: 'The Portfolio page, demo data.'
	};

	const notes: LandingNote[] = [
		{ x: '15%', y: '20%', title: 'Value, change and profit.', body: 'For any period you pick.' },
		{ x: '48%', y: '66%', title: 'Worth against cost.', body: 'The shaded band is your gain.' },
		{ x: '72%', y: '36%', title: 'Allocation.', body: 'Positions ranked by weight.' }
	];

	const { Story } = defineMeta({
		title: 'Organisms/LandingChapter',
		component: LandingChapter,
		tags: ['autodocs']
	});
</script>

<Story name="Playground" asChild>
	<div class="bg-taupe-100 px-8">
		<LandingChapter
			id="invested"
			question="How did my investments really do?"
			answer="Positions are rebuilt from every trade on your broker statement and priced daily."
			{screenshot}
			{notes}
		/>
	</div>
</Story>

<Story name="Without notes" asChild>
	<div class="bg-taupe-100 px-8">
		<LandingChapter
			id="plain"
			question="Is my wealth growing?"
			answer="Every class you own adds up to one net worth."
			screenshot={{
				...screenshot,
				wide: '/landing/assets.jpg',
				wideSize: { width: 2880, height: 1620 },
				narrow: '/landing/assets-phone.jpg'
			}}
			notes={[]}
		/>
	</div>
</Story>
