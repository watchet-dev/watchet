<script lang="ts">
	import type { Delivery, DeliveryState } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Badge from '../overview/Badge.svelte';
	import { ago, stamp } from '../overview/format.js';
	import type { Tone } from '../overview/tone.js';
	import { tdCls } from './ui.js';

	type Props = { delivery: Delivery; channel: string | undefined; now: number };
	let { delivery: d, channel, now }: Props = $props();

	const tones: Record<DeliveryState, Tone> = {
		sent: 'success',
		failed: 'danger',
		pending: 'info',
		skipped: 'neutral'
	};
</script>

<tr class="border-t border-border-subtle hover:bg-fill-hover">
	<td class="{tdCls} whitespace-nowrap text-text-secondary" title={stamp(d.created)}>
		{ago(d.created, now)}
	</td>
	<td class={tdCls}><Badge tone="neutral">{t(`notifications.event.${d.event}`)}</Badge></td>
	<td class={tdCls}>
		<p class="font-medium">{d.title}</p>
		{#if d.error}<p class="text-xs text-text-tertiary">{d.error}</p>{/if}
	</td>
	<td class="{tdCls} text-text-secondary">{channel ?? '—'}</td>
	<td class={tdCls}>
		<Badge tone={tones[d.state] ?? 'neutral'} dot>{t(`notifications.state.${d.state}`)}</Badge>
		{#if d.state === 'pending' && d.next_attempt_ms}
			<p class="mt-0.5 text-xs text-text-tertiary" title={stamp(d.next_attempt_ms)}>
				{t('notifications.state.retry', { n: d.attempts })}
			</p>
		{/if}
	</td>
	<td class="{tdCls} text-right text-text-secondary tabular-nums">{d.attempts}</td>
</tr>
