<script lang="ts">
	import type { Component } from 'svelte';
	import ArrowUp from '@lucide/svelte/icons/arrow-up';
	import Bell from '@lucide/svelte/icons/bell';
	import ChartLine from '@lucide/svelte/icons/chart-line';
	import Check from '@lucide/svelte/icons/check';
	import Info from '@lucide/svelte/icons/info';
	import Send from '@lucide/svelte/icons/send';
	import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
	import type { Delivery, DeliveryEvent } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { cn } from '#lib/utils.js';
	import { formatStamp, formatTime } from '#lib/utils/time.js';
	import { toneTile, type Tone } from '#lib/components/common/styles.js';

	type Props = { delivery: Delivery; channel: string | undefined };
	let { delivery: d, channel }: Props = $props();

	const look: Record<DeliveryEvent, [Component, Tone]> = {
		opened: [TriangleAlert, 'danger'],
		escalated: [ArrowUp, 'danger'],
		reminder: [Bell, 'warning'],
		resolved: [Check, 'success'],
		point: [Info, 'info'],
		summary: [Info, 'neutral'],
		report: [ChartLine, 'info'],
		test: [Send, 'neutral']
	};
	const [Icon, tone] = $derived(look[d.event] ?? [Info, 'neutral']);
	const delivered = $derived(
		channel
			? t(`overview.delivery.${d.state}`, { channel })
			: t(`overview.delivery.${d.state}_nochannel`)
	);
</script>

<li class="flex items-start gap-4 border-t border-border-subtle px-6 py-3">
	<time
		class="mt-0.5 w-16 shrink-0 font-mono text-[0.8125rem] whitespace-nowrap text-text-tertiary"
		title={formatStamp(d.created)}
	>
		{formatTime(d.created)}
	</time>
	<div class={cn('flex size-7 shrink-0 items-center justify-center rounded-md', toneTile(tone))}>
		<Icon class="size-3.5" />
	</div>
	<div class="min-w-0 flex-1">
		<p class="truncate text-sm leading-5 font-medium">{d.title}</p>
		<p
			class={cn(
				'text-[0.8125rem] leading-5',
				d.state === 'failed' ? 'text-danger' : 'text-text-tertiary'
			)}
		>
			{t(`notifications.event.${d.event}`)} · {delivered}{d.state === 'failed' && d.error
				? `: ${d.error}`
				: ''}
		</p>
	</div>
</li>
