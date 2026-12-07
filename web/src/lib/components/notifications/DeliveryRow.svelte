<script lang="ts">
	import type { Delivery, DeliveryState } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Badge from '#lib/components/common/StatusBadge.svelte';
	import { formatStamp, recentTime } from '#lib/utils/time.js';
	import type { Tone } from '#lib/components/common/styles.js';
	import * as Table from '#lib/components/ui/table/index.js';

	type Props = { delivery: Delivery; channel: string | undefined; now: number };
	let { delivery: d, channel, now }: Props = $props();

	const tones: Record<DeliveryState, Tone> = {
		sent: 'success',
		failed: 'danger',
		pending: 'info',
		skipped: 'neutral'
	};
</script>

<Table.Row>
	<Table.Cell class="whitespace-nowrap text-text-secondary" title={formatStamp(d.created)}>
		{recentTime(d.created, now)}
	</Table.Cell>
	<Table.Cell>
		<Badge dot={false} tone="neutral">{t(`notifications.event.${d.event}`)}</Badge>
	</Table.Cell>
	<Table.Cell>
		<p class="font-medium">{d.title}</p>
		{#if d.error}<p class="text-xs text-text-tertiary">{d.error}</p>{/if}
	</Table.Cell>
	<Table.Cell class="text-text-secondary">{channel ?? '—'}</Table.Cell>
	<Table.Cell>
		<Badge tone={tones[d.state] ?? 'neutral'}>{t(`notifications.state.${d.state}`)}</Badge>
		{#if d.state === 'pending' && d.next_attempt_ms}
			<p class="mt-0.5 text-xs text-text-tertiary" title={formatStamp(d.next_attempt_ms)}>
				{t('notifications.state.retry', { n: d.attempts })}
			</p>
		{/if}
	</Table.Cell>
	<Table.Cell class="text-right text-text-secondary tabular-nums">{d.attempts}</Table.Cell>
</Table.Row>
