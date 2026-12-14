<script lang="ts">
	import { pollEvery, updateState } from './update.js';
	import ConfirmDialog from '#lib/components/common/ConfirmDialog.svelte';
	import Pager from '#lib/components/common/Pager.svelte';
	import { api, ws, type Page } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Command } from '#lib/api/types/servers.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import SelectInput from '#lib/components/common/SelectInput.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import CommandItem from './CommandItem.svelte';

	type Props = { current: string; release: string; slug: string; id: string; canWrite: boolean };
	let { current, release, slug, id, canWrite }: Props = $props();

	const path = $derived(ws(slug, `/servers/${encodeURIComponent(id)}/commands`));
	const res = poll(
		(signal) => api.get<Page<Command>>(path, { query: { limit: 200 }, signal }),
		(): number => pollEvery(latest?.state)
	);
	$effect(() => res.start());

	const STATES = ['pending', 'sent', 'acked', 'done', 'failed', 'outcome_unknown'] as const;
	let stateFilter = $state('');
	// The update status above reads the unfiltered list; a state filter reads its own page.
	const filtered = $derived.by(() => {
		const s = stateFilter;
		const p = path;
		if (!s) return null;
		const query = { limit: 200, state: s };
		return poll((signal) => api.get<Page<Command>>(p, { query, signal }), 15_000);
	});
	$effect(() => filtered?.start());
	const list = $derived(filtered ?? res);

	let busy = $state(false);
	let failure = $state<string | null>(null);
	let confirmOpen = $state(false);

	const latest: Command | undefined = $derived(
		res.data?.items.find((c) => c.name === 'agent.update')
	);
	const update = $derived(updateState(current, release, canWrite, latest?.state, latest?.result));
	async function handleUpdate() {
		try {
			await api.post<Command>(path, { name: 'agent.update', args: {} });
		} finally {
			void res.refresh();
			void filtered?.refresh();
		}
	}
	async function handleRun(name: string) {
		if (busy) return;
		busy = true;
		failure = null;
		try {
			await api.post<Command>(path, { name, args: {} });
		} catch (err) {
			failure = errorMessage(err, 'servers');
		} finally {
			busy = false;
			void res.refresh();
			void filtered?.refresh();
		}
	}

	const tone = (s: Command['state']) =>
		s === 'done' ? 'ok' : s === 'failed' || s === 'outcome_unknown' ? 'danger' : 'neutral';
</script>

<div class="flex flex-col gap-4">
	{#if update.available || latest}
		<div class="flex flex-wrap items-center gap-3">
			{#if current}<span>{t('servers.meta.agent', { v: current })}</span>{/if}
			{#if update.available}<span>{t('servers.commands.available', { v: release })}</span>{/if}
			{#if update.action}<Button onclick={() => (confirmOpen = true)}>
					{t('servers.commands.update')}
				</Button>{/if}
			{#if update.phase && latest}<StatusBadge tone={tone(latest.state)}>
					{t(`servers.commands.state.${update.phase}`)}
				</StatusBadge>{/if}
			{#if latest?.error && update.available}<Callout tone="danger">{latest.error}</Callout>{/if}
		</div>
	{/if}
	{#if canWrite}
		<div class="flex items-center gap-3">
			<Button loading={busy} onclick={() => handleRun('agent.info')}>
				{t('servers.commands.run_info')}
			</Button>
			<span class="text-[0.8125rem] text-text-tertiary">{t('servers.commands.run_info_help')}</span>
		</div>
	{/if}
	{#if failure}<Callout tone="danger">{failure}</Callout>{/if}
	<ConfirmDialog
		bind:open={confirmOpen}
		title={t('servers.commands.update')}
		description={t('servers.commands.confirm_update', { v: release })}
		confirmLabel={t('servers.commands.update')}
		tone="primary"
		scope="servers"
		onconfirm={handleUpdate}
	/>

	<SelectInput
		class="w-48"
		aria-label={t('servers.commands.filter')}
		bind:value={stateFilter}
		options={[
			{ value: '', label: t('servers.commands.all_states') },
			...STATES.map((s) => ({ value: s, label: t(`servers.commands.state.${s}`) }))
		]}
	/>
	{#if list.error && !list.data}
		<ErrorState error={list.error} onretry={list.refresh} />
	{:else if !list.data}
		<Skeleton class="h-40 rounded-xl" />
	{:else if list.data.items.length === 0}
		<Card.Root>
			<EmptyState
				title={t(stateFilter ? 'servers.commands.none_state' : 'servers.commands.none')}
			/>
		</Card.Root>
	{:else}
		<Card.Root class="gap-0 py-0">
			<Pager items={list.data.items}>
				{#snippet children(pageItems: Command[])}
					<ul class="divide-y divide-border-subtle">
						{#each pageItems as c (c.id)}<li class="px-5 py-3">
								<CommandItem command={c} />
							</li>{/each}
					</ul>
				{/snippet}
			</Pager>
		</Card.Root>
	{/if}
</div>
