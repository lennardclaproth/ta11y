<script lang="ts">
	import LandingChapter from '$lib/components/organisms/landing-chapter/LandingChapter.svelte';
	import LegalLinks from '$lib/components/molecules/legal-links/LegalLinks.svelte';
	import type {
		LandingNote,
		LandingScreenshot
	} from '$lib/components/organisms/landing-chapter/landing-chapter.types';
	import {
		baseButtonClasses,
		buttonShapeClasses,
		buttonSizeClasses,
		intentVariantClasses
	} from '$lib/components/atoms/button/button.variants';

	type Props = {
		/** A signed-in visitor gets a way into the app instead of a sign-in. */
		signedIn?: boolean;
		/** While the session is unknown the action keeps its place but is not shown, so it
		 *  never reads "Sign in" to someone who is signed in. */
		resolving?: boolean;
		class?: string;
	};

	let { signedIn = false, resolving = false, class: className = '' }: Props = $props();

	const action = $derived(
		signedIn ? { label: 'Go to account', href: '/cashflow' } : { label: 'Sign in', href: '/login' }
	);

	type Chapter = {
		id: string;
		question: string;
		topic: string;
		answer: string;
		screenshot: LandingScreenshot;
		notes: LandingNote[];
	};

	// The one filled action per region is a link, drawn as the primary button.
	const actionBaseClasses = [
		baseButtonClasses,
		buttonSizeClasses.lg,
		buttonShapeClasses.default,
		intentVariantClasses.primary.solid,
		'px-6 font-medium'
	].join(' ');

	const actionClasses = $derived(
		[actionBaseClasses, resolving ? 'invisible' : ''].filter(Boolean).join(' ')
	);

	const chapters: Chapter[] = [
		{
			id: 'spent',
			question: 'Where did my money go?',
			topic: 'Cashflow, tags and goals',
			answer:
				'Every transaction from your statements, tagged by you, a rule or an AI app, and read as monthly totals and per-tag rings. Transfers between your own accounts stay out.',
			screenshot: {
				wide: '/landing/cashflow.jpg',
				wideSize: { width: 2880, height: 1520 },
				narrow: '/landing/cashflow-phone.jpg',
				narrowSize: { width: 1170, height: 1380 },
				alt: 'The Cashflow page: a net trend line, an incoming ring led by salary, an outgoing ring led by rent, and net worth in the masthead',
				caption: 'The Cashflow page, demo data.'
			},
			notes: [
				{
					x: '20%',
					y: '62%',
					title: 'Net trend.',
					body: 'Drag across it to zoom into any stretch of the period.'
				},
				{
					x: '45%',
					y: '36%',
					title: 'Incoming and outgoing.',
					body: 'As rings or ranked bars; select a tag to filter the ledger to it.'
				},
				{
					x: '61%',
					y: '8%',
					title: 'Net worth, everywhere.',
					body: 'With its change over the period, at the top of every page.'
				},
				{
					x: '88%',
					y: '20%',
					title: 'Wealth goal.',
					body: 'Each month scored on the share of income you set aside.'
				}
			]
		},
		{
			id: 'invested',
			question: 'How did my investments really do?',
			topic: 'Portfolio performance',
			answer:
				'Positions are rebuilt from every trade on your broker statement and priced daily, share splits included. The gain between what you put in and what it is worth is drawn, not estimated.',
			screenshot: {
				wide: '/landing/portfolio.jpg',
				wideSize: { width: 2880, height: 1660 },
				narrow: '/landing/portfolio-phone.jpg',
				narrowSize: { width: 1170, height: 2532 },
				alt: 'The Portfolio page: market value, change in period and total profit, a value against cost basis chart, and allocation per position',
				caption: 'The Portfolio page, demo data.'
			},
			notes: [
				{
					x: '15%',
					y: '20%',
					title: 'Value, change and profit.',
					body: 'For any period you pick, with dividends and costs per position.'
				},
				{
					x: '48%',
					y: '66%',
					title: 'Worth against cost.',
					body: 'The shaded band is your gain; switch to time-weighted return.'
				},
				{
					x: '72%',
					y: '36%',
					title: 'Allocation.',
					body: 'Positions ranked by weight, matched to their listing by ISIN.'
				},
				{
					x: '60%',
					y: '31%',
					title: 'Rebuild.',
					body: 'Add or correct a trade and the portfolio recomputes in the background.'
				}
			]
		},
		{
			id: 'growing',
			question: 'Is my wealth growing?',
			topic: 'Assets and net worth',
			answer:
				'Savings, crypto, property and your portfolio add up to one net worth, stacked by class over time, with growth kept apart from the money you paid in.',
			screenshot: {
				wide: '/landing/assets.jpg',
				wideSize: { width: 2880, height: 1620 },
				narrow: '/landing/assets-phone.jpg',
				narrowSize: { width: 1170, height: 1860 },
				alt: 'The Assets page: worth stacked by class over the year and the distribution per class with its growth',
				caption: 'The Assets page, demo data.'
			},
			notes: [
				{
					x: '30%',
					y: '62%',
					title: 'Worth by class.',
					body: 'Every class stacked over time; drag to zoom.'
				},
				{
					x: '67%',
					y: '26%',
					title: 'Distribution.',
					body: 'Each class’s share at the end of the period.'
				},
				{
					x: '89%',
					y: '22%',
					title: 'Growth.',
					body: 'Within the period, apart from what you added.'
				},
				{
					x: '19%',
					y: '24.6%',
					title: 'Your classes.',
					body: 'Crypto priced daily; other items keep the worth you set.'
				}
			]
		}
	];

	const conversation = [
		{ who: 'You', text: 'Tag my untagged December transactions with the tags I already use.' },
		{
			who: 'Claude',
			text: 'Tagged 38 of 41 with your existing tags: groceries 14, dining 7, entertainment 7, transport 6, utilities 4. Three could be groceries or dining, so I left them for you.'
		},
		{ who: 'You', text: 'Ignore the transfers to my savings account from now on.' },
		{
			who: 'Claude',
			text: 'Created an ignore rule for “Savings” on outgoing ING rows. It matches 12 past transactions; want me to apply it to those too?'
		}
	];

	const neverAsked = [
		{
			title: 'Your bank login',
			body: 'ta11y reads the CSV files you download. No bank connection, no aggregator.'
		},
		{ title: 'A password', body: 'You sign in with an identity provider you already use.' },
		{
			title: 'More than it needs',
			body: 'An account id and an email. Uploaded files are removed once imported.'
		},
		{ title: 'Your card number', body: 'Credit card statements are stored without it.' }
	];
</script>

<div
	class={[
		'min-h-screen bg-taupe-100 text-slate-700 tabular-nums selection:bg-amber-200 selection:text-slate-900',
		className
	]
		.filter(Boolean)
		.join(' ')}
>
	<header class="mx-auto max-w-7xl px-4 pt-5 lg:px-8">
		<div class="flex flex-wrap items-end justify-between gap-4 border-b-2 border-slate-900 pb-3.5">
			<a href="/" class="font-heading text-[2.125rem] leading-none text-slate-900 no-underline"
				>ta11y</a
			>
			<a href={action.href} class={actionClasses} aria-hidden={resolving || undefined}
				>{action.label}</a
			>
		</div>
	</header>

	<main>
		<div class="mx-auto max-w-7xl px-4 lg:px-8">
			<section aria-labelledby="landing-title" class="pt-14 sm:pt-20">
				<h1
					id="landing-title"
					class="max-w-6xl text-[clamp(3.25rem,8.5vw,8rem)] leading-[0.94] tracking-[-0.04em] text-balance"
				>
					Three questions about your money. One ledger that answers them.
				</h1>
				<div class="mt-10 flex flex-wrap items-center gap-x-12 gap-y-6">
					<p class="max-w-2xl flex-1 basis-96 text-lg leading-relaxed">
						Import the statements from your bank and broker. ta11y sorts the cashflow, rebuilds your
						investments and adds up everything you own.
					</p>
					<a href={action.href} class={actionClasses} aria-hidden={resolving || undefined}
						>{action.label}</a
					>
				</div>

				<nav
					aria-label="The three questions"
					class="mt-16 grid grid-cols-1 border-t border-slate-900 sm:mt-18 md:grid-cols-3"
				>
					{#each chapters as chapter (chapter.id)}
						<a
							href={`#${chapter.id}`}
							class="group flex flex-col gap-1.5 border-b border-slate-900 py-4.5 pr-6 no-underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-slate-700"
						>
							<span
								class="font-heading text-[1.75rem] leading-tight text-slate-900 group-hover:text-amber-700"
								>{chapter.question}</span
							>
							<span class="text-sm text-slate-600">{chapter.topic}</span>
						</a>
					{/each}
				</nav>
			</section>

			{#each chapters as chapter (chapter.id)}
				<LandingChapter
					id={chapter.id}
					question={chapter.question}
					answer={chapter.answer}
					screenshot={chapter.screenshot}
					notes={chapter.notes}
				/>
			{/each}
		</div>

		<section aria-labelledby="ask-title" class="mt-16 bg-slate-900 text-slate-300 sm:mt-18">
			<div class="mx-auto flex max-w-7xl flex-wrap gap-14 px-4 py-20 sm:py-24 lg:px-8">
				<div class="flex min-w-0 flex-1 basis-96 flex-col gap-5">
					<h2
						id="ask-title"
						class="text-[clamp(2.75rem,7vw,6rem)] leading-[0.98] tracking-[-0.035em] text-taupe-50"
					>
						Or just ask.
					</h2>
					<p class="max-w-lg text-[1.0625rem] leading-relaxed">
						Connect Claude or ChatGPT to ta11y and let it do the tagging. It asks your consent
						first, changes only your cashflow, reads your portfolio without touching it, reuses your
						tags and never deletes anything. Every tag it sets says which app set it, and you
						disconnect it at once.
					</p>
				</div>
				<figure class="m-0 min-w-0 flex-1 basis-[30rem] border-t border-slate-600">
					<dl aria-label="Example conversation with an AI app connected to ta11y">
						{#each conversation as message, index (index)}
							<div class="flex gap-4.5 border-b border-slate-700 py-4.5">
								<dt
									class={[
										'w-16 shrink-0 text-[0.8125rem] font-semibold',
										message.who === 'You' ? 'text-slate-400' : 'text-amber-400'
									].join(' ')}
								>
									{message.who}
								</dt>
								<dd class="text-base leading-relaxed text-slate-100">{message.text}</dd>
							</div>
						{/each}
					</dl>
					<figcaption class="pt-3 text-xs text-slate-400">
						Example conversation, demo data.
					</figcaption>
				</figure>
			</div>
		</section>

		<section
			aria-labelledby="never-title"
			class="mx-auto max-w-7xl px-4 pt-20 pb-6 sm:pt-24 lg:px-8"
		>
			<h2 id="never-title" class="mb-9 text-[2.75rem] leading-tight">
				And a few things it never asks for.
			</h2>
			<ul class="grid grid-cols-1 gap-x-10 sm:grid-cols-2 lg:grid-cols-4">
				{#each neverAsked as item (item.title)}
					<li class="border-t border-slate-400 pt-3.5 pb-6">
						<h3 class="mb-1.5 text-2xl">{item.title}</h3>
						<p class="text-[0.9375rem] leading-relaxed">{item.body}</p>
					</li>
				{/each}
			</ul>
		</section>

		<section aria-labelledby="signin-title" class="mx-auto max-w-7xl px-4 pt-16 pb-24 lg:px-8">
			<div class="flex flex-wrap items-end justify-between gap-8 border-t-2 border-slate-900 pt-10">
				<div class="flex flex-1 basis-[32rem] flex-col gap-4">
					<h2
						id="signin-title"
						class="text-[clamp(2.75rem,6.5vw,5.5rem)] leading-[0.98] tracking-[-0.035em]"
					>
						Get your answers.
					</h2>
					<p class="max-w-xl text-base leading-relaxed text-slate-600">
						{#if signedIn}
							You're signed in. Your ledger is where you left it.
						{:else}
							ta11y is invitation-only for now. Already invited? Sign in with an account you have;
							ta11y never sees a password.
						{/if}
					</p>
				</div>
				<a href={action.href} class={actionClasses} aria-hidden={resolving || undefined}
					>{action.label}</a
				>
			</div>
		</section>
	</main>

	<footer class="mx-auto max-w-7xl px-4 pb-8 lg:px-8">
		<div
			class="flex flex-wrap items-center justify-between gap-3 border-t border-slate-400 pt-4.5 text-[0.8125rem] text-slate-600"
		>
			<span class="font-heading text-[1.375rem] text-slate-900">ta11y</span>
			<LegalLinks />
			<span>Screenshots show demo data.</span>
		</div>
	</footer>
</div>
