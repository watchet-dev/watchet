<script lang="ts">
	// History tab: notifications_log with filters channel / ok / event, 50 per page (Stage 1 A.11), and
	// the incident filter an incident page links with (`?incident=`).
	import History from '@lucide/svelte/icons/history';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api, type Page } from '#lib/api/http.js';
	import { poll, type Resource } from '#lib/api/poll.svelte.js';
	import type { Channel, Delivery } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import DeliveryRow from './DeliveryRow.svelte';
	import HistoryFilters from './HistoryFilters.svelte';
	import * as Table from '#lib/components/ui/table/index.js';
	import { alertsPath } from './scope.js';

	/** `slug` null: the hub's own delivery log. */
	type Props = { slug: string | null; channels: Resource<Channel[]> };
	let { slug, channels }: Props = $props();

	let channel = $state('');
	let event = $state('');
	let ok = $state('');
	let incident = $state(page.url.searchParams.get('incident') ?? '');
	/** Cursors of the pages seen so far; the last one is the current page. */
	let cursors = $state<(string | null)[]>([null]);

	const log = $derived.by(() => {
		const query = {
			incident: incident || null,
			channel: channel || null,
			event: event || null,
			ok: ok || null,
			limit: 50,
			cursor: cursors[cursors.length - 1]
		};
		const s = slug;
		return poll(
			(signal) => api.get<Page<Delivery>>(alertsPath(s, '/notifications'), { query, signal }),
			30_000
		);
	});
	$effect(() => log.start());

	const names = $derived(new Map((channels.data ?? []).map((c) => [c.id, c.name])));
	const filtered = $derived(!!(channel || event || ok || incident));
	let now = $state(Date.now());
	$effect(() => {
		void log.data;
		now = Date.now();
	});

	const resetPages = () => (cursors = [null]);

	function handleClearIncident() {
		incident = '';
		resetPages();
		// A real navigation, not a shallow one, so page.url drops the incident too and a later
		// return to this tab does not bring the filter back.
		const url = new URL(page.url.href);
		url.searchParams.delete('incident');
		void goto(url.pathname + url.search, { replace: true });
	}
</script>

<HistoryFilters
	channels={channels.data ?? []}
	bind:channel
	bind:event
	bind:ok
	{incident}
	onchange={resetPages}
	onclearincident={handleClearIncident}
/>

{#if log.error && !log.data}
	<ErrorState error={log.error} onretry={log.refresh} />
{:else if !log.data}
	<Skeleton class="h-64 rounded-xl" />
{:else if log.data.items.length === 0 && cursors.length === 1}
	<div class="rounded-xl border border-border-subtle bg-surface">
		<EmptyState
			icon={History}
			title={filtered ? t('notifications.history.no_match') : t('notifications.history.empty')}
			text={filtered ? undefined : t('notifications.history.empty_text')}
		/>
	</div>
{:else}
	<div class="overflow-hidden rounded-xl border border-border-subtle bg-surface">
		<Table.Root>
			<Table.Header>
				<Table.Row>
					<Table.Head>{t('notifications.col.time')}</Table.Head>
					<Table.Head>{t('notifications.col.event')}</Table.Head>
					<Table.Head>{t('notifications.col.title')}</Table.Head>
					<Table.Head>{t('notifications.col.channel')}</Table.Head>
					<Table.Head>{t('notifications.col.state')}</Table.Head>
					<Table.Head class="text-right">{t('notifications.col.attempts')}</Table.Head>
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each log.data.items as d (d.id)}
					<DeliveryRow
						{slug}
						delivery={d}
						channel={d.channel_id ? names.get(d.channel_id) : undefined}
						{now}
					/>
				{/each}
			</Table.Body>
		</Table.Root>
	</div>
	<div class="mt-4 flex justify-end gap-2">
		<Button
			variant="outline"
			disabled={cursors.length === 1}
			onclick={() => (cursors = cursors.slice(0, -1))}
		>
			{t('notifications.page.prev')}
		</Button>
		<Button
			variant="outline"
			disabled={!log.data.next_cursor}
			onclick={() => (cursors = [...cursors, log.data?.next_cursor ?? null])}
		>
			{t('notifications.page.next')}
		</Button>
	</div>
{/if}
