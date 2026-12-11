<script lang="ts">
	import Link from '$lib/components/atoms/link/Link.svelte';
	import { legalPages } from '$lib/legal/operator';

	type Props = {
		class?: string;
	};

	let { class: className = '' }: Props = $props();
</script>

<nav aria-label="Legal" class={className}>
	<ul class="flex flex-wrap gap-x-5 gap-y-1">
		{#each legalPages as link (link.href)}
			<li><Link href={link.href} size="sm" underline="always">{link.label}</Link></li>
		{/each}
	</ul>
</nav>
