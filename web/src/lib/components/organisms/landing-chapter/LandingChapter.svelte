<script lang="ts">
	import type { LandingNote, LandingScreenshot } from './landing-chapter.types';

	type Props = {
		/** Anchor id, so the opening's index can jump here. */
		id: string;
		question: string;
		answer: string;
		screenshot: LandingScreenshot;
		notes: LandingNote[];
		class?: string;
	};

	let { id, question, answer, screenshot, notes, class: className = '' }: Props = $props();

	const headingId = $derived(`${id}-heading`);
</script>

<section
	{id}
	aria-labelledby={headingId}
	class={['scroll-mt-6 pt-16 pb-6 sm:pt-24', className].filter(Boolean).join(' ')}
>
	<h2
		id={headingId}
		class="max-w-5xl text-5xl leading-none tracking-tight text-balance sm:text-6xl lg:text-8xl"
	>
		{question}
	</h2>
	<p class="mt-6 max-w-2xl text-lg leading-relaxed text-slate-700">{answer}</p>

	<figure class="mt-10 sm:mt-12">
		<!-- The markers are placed for the wide capture, so a phone gets the narrow capture
		     without them; the numbered notes below still explain it. -->
		<div class="relative hidden border border-slate-400 bg-white sm:block">
			<img
				src={screenshot.wide}
				alt={screenshot.alt}
				width={screenshot.wideSize.width}
				height={screenshot.wideSize.height}
				class="block h-auto w-full"
				loading="lazy"
			/>
			{#each notes as note, index (note.title)}
				<span
					aria-hidden="true"
					class="absolute flex size-6 -translate-x-1/2 -translate-y-1/2 items-center justify-center rounded-full bg-slate-900 text-xs font-semibold text-amber-400 ring-4 ring-amber-400/55 lg:size-8 lg:text-sm"
					style:left={note.x}
					style:top={note.y}
				>
					{index + 1}
				</span>
			{/each}
		</div>
		<div class="max-w-sm border border-slate-400 bg-taupe-100 sm:hidden">
			<img
				src={screenshot.narrow}
				alt={screenshot.alt}
				width={screenshot.narrowSize.width}
				height={screenshot.narrowSize.height}
				class="block h-auto w-full"
				loading="lazy"
			/>
		</div>
		<figcaption class="pt-2.5 text-xs text-slate-600">{screenshot.caption}</figcaption>
	</figure>

	<ol class="mt-8 grid grid-cols-1 gap-x-10 sm:grid-cols-2 lg:grid-cols-4">
		{#each notes as note, index (note.title)}
			<li class="flex gap-3.5 border-t border-slate-400 pt-3.5 pb-6">
				<span
					aria-hidden="true"
					class="hidden size-6.5 shrink-0 items-center justify-center rounded-full bg-slate-900 text-xs font-semibold text-amber-400 sm:flex"
				>
					{index + 1}
				</span>
				<p class="text-[0.9375rem] leading-relaxed text-slate-700">
					<strong class="font-semibold text-slate-900">{note.title}</strong>
					{note.body}
				</p>
			</li>
		{/each}
	</ol>
</section>
