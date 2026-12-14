<script lang="ts">
	// History tab: notifications_log with filters channel / ok / event, 50 per page (Stage 1 A.11).
	import History from '@lucide/svelte/icons/history';
	import { api, type Page } from '#lib/api/http.js';
	import { poll, type Resource } from '#lib/api/poll.svelte.js';
	import type { Channel, Delivery } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import DeliveryRow from './DeliveryRow.svelte';
	import * as Table from '#lib/components/ui/table/index.js';
	import SelectInput from '#lib/components/common/SelectInput.svelte';
	import { alertsPath } from './scope.js';

	/** `slug` null: the hub's own delivery log. */
	type Props = { slug: string | null; channels: Resource<Channel[]> };
	let { slug, channels }: Props = $props();

	const events = ['opened', 'escalated', 'reminder', 'resolved', 'point', 'summary', 'test'];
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
			(signal) => api.get<Page<Delivery>>(alertsPath(s, '/notifications'), { query, signal }),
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
	<SelectInput
		class="w-48"
		bind:value={channel}
		onchange={resetPages}
		aria-label={t('notifications.col.channel')}
		options={[
			{ value: '', label: t('notifications.filter.all_channels') },
			...(channels.data ?? []).map((c) => ({ value: c.id, label: c.name }))
		]}
	/>
	<SelectInput
		class="w-44"
		bind:value={event}
		onchange={resetPages}
		aria-label={t('notifications.col.event')}
		options={[
			{ value: '', label: t('notifications.filter.all_events') },
			...events.map((e) => ({ value: e, label: t(`notifications.event.${e}`) }))
		]}
	/>
	<SelectInput
		class="w-40"
		bind:value={ok}
		onchange={resetPages}
		aria-label={t('notifications.col.state')}
		options={[
			{ value: '', label: t('notifications.filter.any_result') },
			{ value: 'true', label: t('notifications.filter.ok') },
			{ value: 'false', label: t('notifications.filter.not_ok') }
		]}
	/>
</div>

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
