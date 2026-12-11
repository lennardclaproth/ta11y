<script lang="ts">
	import type { Snippet } from 'svelte';

	import LegalLinks from '$lib/components/molecules/legal-links/LegalLinks.svelte';
	import NoticeBand from '$lib/components/molecules/notice-band/NoticeBand.svelte';

	type Props = {
		title: string;
		/** When the text last changed, as shown to the reader. */
		updated: string;
		/** A text not yet reviewed says so above itself. */
		draft?: boolean;
		class?: string;
		children?: Snippet;
	};

	let { title, updated, draft = false, class: className = '', children }: Props = $props();
</script>

<div class={['min-h-screen bg-taupe-100 text-slate-700', className].filter(Boolean).join(' ')}>
	<header class="mx-auto max-w-3xl px-4 pt-5 sm:px-6">
		<div class="border-b-2 border-slate-900 pb-3.5">
			<a
				href="/"
				class="font-heading text-[2.125rem] leading-none text-slate-900 no-underline focus-visible:rounded-sm focus-visible:ring-2 focus-visible:ring-slate-700 focus-visible:ring-offset-2 focus-visible:outline-none"
				>ta11y</a
			>
		</div>
	</header>

	<main class="mx-auto max-w-3xl px-4 pt-12 pb-16 sm:px-6">
		<h1 class="text-5xl leading-tight tracking-tight text-balance">{title}</h1>
		<p class="mt-3 text-sm text-slate-600">Last updated {updated}</p>

		{#if draft}
			<NoticeBand intent="info" gutter="none" class="mt-8" title="Draft">
				This text has not been reviewed yet and may change before ta11y opens to the public.
			</NoticeBand>
		{/if}

		<article
			class="mt-10 text-base leading-relaxed [&_a]:underline [&_a]:underline-offset-2 [&_h2]:mt-12 [&_h2]:mb-3 [&_h2]:border-t [&_h2]:border-slate-400 [&_h2]:pt-4 [&_h2]:text-3xl [&_h2]:text-slate-900 [&_li]:mt-1.5 [&_p]:mt-4 [&_strong]:font-semibold [&_strong]:text-slate-900 [&_ul]:mt-3 [&_ul]:list-disc [&_ul]:pl-5"
		>
			{@render children?.()}
		</article>
	</main>

	<footer class="mx-auto max-w-3xl px-4 pb-8 sm:px-6">
		<div class="flex flex-wrap items-center justify-between gap-3 border-t border-slate-400 pt-4.5">
			<a
				href="/"
				class="font-heading text-[1.375rem] text-slate-900 no-underline focus-visible:rounded-sm focus-visible:ring-2 focus-visible:ring-slate-700 focus-visible:ring-offset-2 focus-visible:outline-none"
				>ta11y</a
			>
			<LegalLinks />
		</div>
	</footer>
</div>
