<script lang="ts">
	// One delivery: when it was queued, its event, title (linked to its incident), channel, state
	// with the delivery time or the next retry, and attempts.
	import { ws } from '#lib/api/http.js';
	import type { Delivery, DeliveryState } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Badge from '#lib/components/common/StatusBadge.svelte';
	import { formatStamp, recentTime } from '#lib/utils/time.js';
	import type { Tone } from '#lib/components/common/styles.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import { deliveryError } from './deliveryErrors.js';

	/** `slug` null: a delivery of the hub's own alerts. */
	type Props = {
		slug: string | null;
		delivery: Delivery;
		channel: string | undefined;
		now: number;
	};
	let { slug, delivery: d, channel, now }: Props = $props();

	const tones: Record<DeliveryState, Tone> = {
		sent: 'success',
		failed: 'danger',
		pending: 'info',
		skipped: 'neutral'
	};
	// A delivery of a workspace incident links to the incident's page; hub-level ones have none.
	const incidentHref = $derived(
		d.incident_id && slug !== null
			? ws(slug, `/incidents/${encodeURIComponent(d.incident_id)}`)
			: undefined
	);
</script>

<Table.Row>
	<Table.Cell class="whitespace-nowrap text-text-secondary" title={formatStamp(d.created)}>
		{recentTime(d.created, now)}
	</Table.Cell>
	<Table.Cell>
		<Badge dot={false} tone="neutral">{t(`notifications.event.${d.event}`)}</Badge>
	</Table.Cell>
	<Table.Cell>
		{#if incidentHref}
			<a href={incidentHref} class="block font-medium hover:underline">{d.title}</a>
		{:else}<p class="font-medium">{d.title}</p>{/if}
		{#if d.error}
			<p
				class="min-w-64 text-xs whitespace-normal {d.state === 'sent'
					? 'text-warning'
					: 'text-text-tertiary'}"
			>
				{deliveryError(d.error)}
			</p>
		{/if}
	</Table.Cell>
	<Table.Cell class="text-text-secondary">{channel ?? '—'}</Table.Cell>
	<Table.Cell>
		<Badge tone={tones[d.state] ?? 'neutral'}>{t(`notifications.state.${d.state}`)}</Badge>
		{#if d.sent_ms}
			<p class="mt-0.5 text-xs text-text-tertiary" title={formatStamp(d.sent_ms)}>
				{t('notifications.state.sent_at', { time: recentTime(d.sent_ms, now) })}
			</p>
		{:else if d.state === 'pending' && d.next_attempt_ms}
			<p class="mt-0.5 text-xs text-text-tertiary" title={formatStamp(d.next_attempt_ms)}>
				{t('notifications.state.retry', { n: d.attempts })}
			</p>
		{/if}
	</Table.Cell>
	<Table.Cell class="text-right text-text-secondary tabular-nums">{d.attempts}</Table.Cell>
</Table.Row>
