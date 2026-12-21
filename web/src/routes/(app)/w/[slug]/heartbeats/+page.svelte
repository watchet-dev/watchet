<script lang="ts">
	// /w/[slug]/heartbeats (S10-UI-1): every heartbeat, read again every 15 s. A new heartbeat opens
	// its page, where its ping URL is.
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import HeartPulse from '@lucide/svelte/icons/heart-pulse';
	import Plus from '@lucide/svelte/icons/plus';
	import { ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Heartbeat } from '#lib/api/types/heartbeats.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import PageHeader from '#lib/components/common/PageHeader.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import GroupedList from '#lib/components/groups/GroupedList.svelte';
	import HeartbeatSheet from '#lib/components/heartbeats/HeartbeatSheet.svelte';
	import HeartbeatsTable from '#lib/components/heartbeats/HeartbeatsTable.svelte';
	import { listHeartbeats } from '#lib/components/heartbeats/api.js';

	const slug = $derived(page.params.slug ?? '');
	const canWrite = $derived(auth.can(slug, 'heartbeats.manage'));
	const res = poll((signal) => listHeartbeats(slug, signal), 15_000);
	$effect(() => res.start());
	const items = $derived(res.data ?? []);
	let sheetOpen = $state(false);

	function handleSaved(h: Heartbeat) {
		void goto(ws(slug, `/heartbeats/${h.id}`));
	}
</script>

<PageHeader
	title={t('heartbeats.title')}
	subtitle={res.data ? tn('heartbeats.count', items.length) : undefined}
>
	{#snippet actions()}
		{#if canWrite}
			<Button onclick={() => (sheetOpen = true)}><Plus />{t('heartbeats.add')}</Button>
		{/if}
	{/snippet}
</PageHeader>

{#if res.error && !res.data}
	<ErrorState error={res.error} onretry={res.refresh} />
{:else if !res.data}
	<div class="flex flex-col gap-2">
		{#each [0, 1, 2, 3, 4] as i (i)}<Skeleton class="h-12" />{/each}
	</div>
{:else if items.length === 0}
	<EmptyState
		icon={HeartPulse}
		title={t('heartbeats.empty.title')}
		text={t('heartbeats.empty.text')}
	>
		{#snippet actions()}
			{#if canWrite}
				<Button onclick={() => (sheetOpen = true)}><Plus />{t('heartbeats.add')}</Button>
			{/if}
		{/snippet}
	</EmptyState>
{:else}
	<div class="flex flex-col gap-4">
		{#if res.error}<ErrorState error={res.error} onretry={res.refresh} />{/if}
		<GroupedList
			cfg={{ kind: 'heartbeats', slug, label: (h: Heartbeat) => h.name }}
			{items}
			onrefresh={res.refresh}
		>
			{#snippet children(rows, select)}
				<HeartbeatsTable {slug} items={rows} {select} />
			{/snippet}
		</GroupedList>
	</div>
{/if}

{#if canWrite}
	<HeartbeatSheet bind:open={sheetOpen} {slug} onsaved={handleSaved} />
{/if}
