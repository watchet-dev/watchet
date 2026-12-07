<script lang="ts">
	// History tab: notifications_log with filters channel / ok / event, 50 per page (Stage 1 A.11).
	import History from '@lucide/svelte/icons/history';
	import { api, ws, type Page } from '#lib/api/http.js';
	import { poll, type Resource } from '#lib/api/poll.svelte.js';
	import type { Channel, Delivery } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Button from '../overview/Button.svelte';
	import EmptyState from '../overview/EmptyState.svelte';
	import ErrorCallout from '../overview/ErrorCallout.svelte';
	import Skeleton from '../overview/Skeleton.svelte';
	import DeliveryRow from './DeliveryRow.svelte';
	import { selectCls, thCls } from './ui.js';

	type Props = { slug: string; channels: Resource<Channel[]> };
	let { slug, channels }: Props = $props();

	const events = ['opened', 'escalated', 'reminder', 'resolved', 'point', 'test'];
	let channel = $state('');
	let event = $state('');
	let ok = $state('');
	/** Cursors of the pages seen so far; the last one is the current page. */
	let cursors = $state<(string | null)[]>([null]);

	const log = $derived.by(() => {
		const query = {
			channel: channel || null,
			event: event || null,
			ok: ok || null,
			limit: 50,
			cursor: cursors[cursors.length - 1]
		};
		const s = slug;
		return poll(
			(signal) => api.get<Page<Delivery>>(ws(s, '/notifications'), { query, signal }),
			30_000
		);
	});
	$effect(() => log.start());

	const names = $derived(new Map((channels.data ?? []).map((c) => [c.id, c.name])));
	const filtered = $derived(!!(channel || event || ok));
	let now = $state(Date.now());
	$effect(() => {
		void log.data;
		now = Date.now();
	});

	const resetPages = () => (cursors = [null]);
</script>

<div class="mb-4 flex items-center gap-3">
	<select
		class="{selectCls} w-48"
		bind:value={channel}
		onchange={resetPages}
		aria-label={t('notifications.col.channel')}
	>
		<option value="">{t('notifications.filter.all_channels')}</option>
		{#each channels.data ?? [] as c (c.id)}<option value={c.id}>{c.name}</option>{/each}
	</select>
	<select
		class="{selectCls} w-44"
		bind:value={event}
		onchange={resetPages}
		aria-label={t('notifications.col.event')}
	>
		<option value="">{t('notifications.filter.all_events')}</option>
		{#each events as e (e)}<option value={e}>{t(`notifications.event.${e}`)}</option>{/each}
	</select>
	<select
		class="{selectCls} w-40"
		bind:value={ok}
		onchange={resetPages}
		aria-label={t('notifications.col.state')}
	>
		<option value="">{t('notifications.filter.any_result')}</option>
		<option value="true">{t('notifications.filter.ok')}</option>
		<option value="false">{t('notifications.filter.not_ok')}</option>
	</select>
</div>

{#if log.error && !log.data}
	<ErrorCallout error={log.error} onretry={log.refresh} />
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
		<table class="w-full">
			<thead>
				<tr>
					<th class={thCls}>{t('notifications.col.time')}</th>
					<th class={thCls}>{t('notifications.col.event')}</th>
					<th class={thCls}>{t('notifications.col.title')}</th>
					<th class={thCls}>{t('notifications.col.channel')}</th>
					<th class={thCls}>{t('notifications.col.state')}</th>
					<th class="{thCls} text-right">{t('notifications.col.attempts')}</th>
				</tr>
			</thead>
			<tbody>
				{#each log.data.items as d (d.id)}
					<DeliveryRow
						delivery={d}
						channel={d.channel_id ? names.get(d.channel_id) : undefined}
						{now}
					/>
				{/each}
			</tbody>
		</table>
	</div>
	<div class="mt-4 flex justify-end gap-2">
		<Button disabled={cursors.length === 1} onclick={() => (cursors = cursors.slice(0, -1))}>
			{t('notifications.page.prev')}
		</Button>
		<Button
			disabled={!log.data.next_cursor}
			onclick={() => (cursors = [...cursors, log.data?.next_cursor ?? null])}
		>
			{t('notifications.page.next')}
		</Button>
	</div>
{/if}
