<script lang="ts">
	// Commands of a server, newest first: the first 20 are read again on each poll, "Show more" adds
	// older pages; a state filter reads its own pages. The update status reads the latest agent.update.
	import { untrack } from 'svelte';
	import { pollEvery, updateState } from './update.js';
	import ConfirmDialog from '#lib/components/common/ConfirmDialog.svelte';
	import { api, type Page } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Command } from '#lib/api/types/servers.js';
	import { DETAIL_PAGE, Paged } from '#lib/components/backups/paged.svelte.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import BackupRunning from './BackupRunning.svelte';
	import CommandList from './CommandList.svelte';
	import { commandsPath } from './commands.js';

	type Props = { current: string; release: string; slug: string; id: string; canWrite: boolean };
	let { current, release, slug, id, canWrite }: Props = $props();

	let stateFilter = $state('');

	const updates = poll(
		(signal) =>
			api.get<Page<Command>>(commandsPath(slug, id, { name: 'agent.update' }), {
				query: { limit: 1 },
				signal
			}),
		(): number => pollEvery(latest?.state)
	);
	const latest: Command | undefined = $derived(updates.data?.items[0]);
	const list = new Paged<Command>(
		() => commandsPath(slug, id, { state: stateFilter }),
		DETAIL_PAGE,
		true
	);
	const refreshList = () => list.refresh((c) => c.id);
	// The poll only times the refresh of page one; the list holds the data.
	const ticker = poll(refreshList, (): number => pollEvery(latest?.state));
	$effect(() =>
		untrack(() => {
			const stopUpdates = updates.start();
			const stopTicker = ticker.start();
			return () => {
				stopUpdates();
				stopTicker();
				list.stop();
			};
		})
	);
	function handleFilter(value: string) {
		stateFilter = value;
		void list.restart();
	}
	const refresh = () => {
		void updates.refresh();
		void refreshList();
	};

	let busy = $state(false);
	let failure = $state<string | null>(null);
	let confirmOpen = $state(false);

	const update = $derived(updateState(current, release, canWrite, latest?.state, latest?.result));
	async function handleUpdate() {
		try {
			await api.post<Command>(commandsPath(slug, id, {}), { name: 'agent.update', args: {} });
		} finally {
			refresh();
		}
	}
	async function handleRun(name: string) {
		if (busy) return;
		busy = true;
		failure = null;
		try {
			await api.post<Command>(commandsPath(slug, id, {}), { name, args: {} });
		} catch (err) {
			failure = errorMessage(err, 'servers');
		} finally {
			busy = false;
			refresh();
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
	>
		<BackupRunning {slug} {id} />
	</ConfirmDialog>

	<CommandList {list} filter={stateFilter} onfilter={handleFilter} />
</div>
