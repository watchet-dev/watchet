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
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import { formatStamp } from '#lib/utils/time.js';
	import { ago } from './format.js';

	type Props = { current: string; release: string; slug: string; id: string; canWrite: boolean };
	let { current, release, slug, id, canWrite }: Props = $props();

	const path = $derived(ws(slug, `/servers/${encodeURIComponent(id)}/commands`));
	const res = poll(
		(signal) => api.get<Page<Command>>(path, { query: { limit: 200 }, signal }),
		(): number => pollEvery(latest?.state)
	);
	$effect(() => res.start());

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
		}
	}

	const tone = (s: Command['state']) =>
		s === 'done' ? 'ok' : s === 'failed' || s === 'outcome_unknown' ? 'danger' : 'neutral';
	const pretty = (v: unknown) => JSON.stringify(v, null, 2);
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

	{#if res.error && !res.data}
		<ErrorState error={res.error} onretry={res.refresh} />
	{:else if !res.data}
		<Skeleton class="h-40 rounded-xl" />
	{:else if res.data.items.length === 0}
		<Card.Root><EmptyState title={t('servers.commands.none')} /></Card.Root>
	{:else}
		<Card.Root class="gap-0 py-0">
			<Pager items={res.data.items}>
				{#snippet children(pageItems: NonNullable<typeof res.data>['items'])}
					<ul class="divide-y divide-border-subtle">
						{#each pageItems as c (c.id)}
							<li class="px-5 py-3">
								<details>
									<summary class="flex cursor-pointer items-center gap-3">
										<span class="font-mono text-[0.8125rem]">{c.name}</span>
										<StatusBadge tone={tone(c.state)}>
											{t(`servers.commands.state.${c.state}`)}
										</StatusBadge>
										<span class="ml-auto text-xs text-text-tertiary" title={formatStamp(c.created)}>
											{ago(c.created)}
										</span>
									</summary>
									{#if c.error}<p class="mt-2 text-[0.8125rem] text-danger">{c.error}</p>{/if}
									{#if c.result != null}
										<pre
											class="mt-2 max-h-96 overflow-auto rounded-md bg-surface-raised p-3 font-mono text-xs">{pretty(
												c.result
											)}</pre>
									{/if}
								</details>
							</li>
						{/each}
					</ul>
				{/snippet}
			</Pager>
		</Card.Root>
	{/if}
</div>
