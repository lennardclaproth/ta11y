<script lang="ts">
	// The AI apps connected to the account through the MCP connector [039]. Disconnecting one
	// ends its access at once: the API revokes its access and refresh tokens together.
	import AppShellTemplate from '$lib/components/templates/app-shell/AppShellTemplate.svelte';
	import TopNavbar from '$lib/components/organisms/top-navbar/TopNavbar.svelte';
	import ConfirmDialog from '$lib/components/organisms/confirm-dialog/ConfirmDialog.svelte';
	import Badge from '$lib/components/atoms/badge/Badge.svelte';
	import Button from '$lib/components/atoms/button/Button.svelte';
	import Panel from '$lib/components/atoms/panel/Panel.svelte';
	import Spinner from '$lib/components/atoms/spinner/Spinner.svelte';
	import Heading from '$lib/components/atoms/typography/Heading.svelte';
	import Text from '$lib/components/atoms/typography/Text.svelte';
	import NoticeBand from '$lib/components/molecules/notice-band/NoticeBand.svelte';
	import { formatDisplayDate } from '$lib/components/molecules/calendar/calendar.utils';
	import { disconnectApp, listConnectedApps } from '$lib/services/connector';
	import { toast } from '$lib/stores/toast.svelte';
	import type { ConnectedApp } from '$lib/api/types';

	let apps = $state<ConnectedApp[]>([]);
	let loading = $state(true);
	let error = $state<string | null>(null);

	let pending = $state<ConnectedApp | null>(null);
	let confirmOpen = $state(false);

	async function load() {
		loading = true;
		error = null;
		try {
			apps = await listConnectedApps();
		} catch {
			error = 'Your connected apps did not load. Check your connection.';
		} finally {
			loading = false;
		}
	}

	$effect(() => {
		void load();
	});

	function askDisconnect(app: ConnectedApp) {
		pending = app;
		confirmOpen = true;
	}

	async function confirmDisconnect() {
		if (!pending) return;
		const app = pending;
		await disconnectApp(app.id);
		apps = apps.filter((candidate) => candidate.id !== app.id);
		toast.success(`${app.client_name} was disconnected.`);
	}

	const day = (iso: string) => formatDisplayDate(iso.slice(0, 10));
</script>

<svelte:head><title>Connected apps · ta11y</title></svelte:head>

<AppShellTemplate>
	{#snippet top()}
		<TopNavbar showPeriod={false} />
	{/snippet}

	<div class="flex min-h-full flex-col gap-5 px-4 pb-6 lg:px-8">
		<div class="flex shrink-0 flex-col gap-1 pt-1">
			<Heading level="h1" size="2xl" class="leading-none">Connected apps</Heading>
			<Text as="p" size="sm" tone="muted">
				AI apps you allowed to use your cashflow, such as Claude through its ta11y connector.
				Disconnecting one ends its access straight away.
			</Text>
		</div>

		<Panel class="max-w-3xl" padding="none">
			{#if loading}
				<div class="flex items-center gap-2 p-4 text-sm text-slate-600" aria-busy="true">
					<Spinner size="sm" />
					Loading connected apps…
				</div>
			{:else if error}
				<NoticeBand intent="error" surface="inset" gutter="panel" title="Couldn't load">
					{error}
					<Button
						size="sm"
						variant="ghost"
						intent="secondary"
						class="ml-2"
						onclick={() => void load()}
					>
						Retry
					</Button>
				</NoticeBand>
			{:else if apps.length === 0}
				<Text as="p" size="sm" tone="muted" class="p-4">
					No apps are connected. Add ta11y as a connector in an AI app to see it here.
				</Text>
			{:else}
				<ul class="divide-y divide-slate-200">
					{#each apps as app (app.id)}
						<li class="flex flex-wrap items-center justify-between gap-3 p-4">
							<div class="min-w-0">
								<p class="flex items-center gap-2 text-sm font-medium text-slate-900">
									<span class="truncate">{app.client_name}</span>
									{#each app.scopes as scope (scope)}
										<Badge
											intent={scope === 'write' ? 'warning' : 'neutral'}
											variant="soft"
											size="sm"
										>
											{scope === 'write' ? 'Can change' : 'Can read'}
										</Badge>
									{/each}
								</p>
								<Text as="p" size="xs" tone="subtle" class="mt-1">
									Connected {day(app.created_at)} · {app.last_used_at
										? `last used ${day(app.last_used_at)}`
										: 'not used yet'}
								</Text>
							</div>
							<Button size="sm" variant="outline" intent="error" onclick={() => askDisconnect(app)}>
								Disconnect
							</Button>
						</li>
					{/each}
				</ul>
			{/if}
		</Panel>
	</div>
</AppShellTemplate>

<ConfirmDialog
	bind:open={confirmOpen}
	title={`Disconnect ${pending?.client_name ?? 'this app'}?`}
	message="It loses access to your cashflow at once. Tags it already set stay. To use it again, connect it again from the app."
	confirmLabel="Disconnect"
	cancelLabel="Keep it"
	failureTitle="Still connected"
	failureText="It could not be disconnected. Try again."
	onConfirm={confirmDisconnect}
/>
