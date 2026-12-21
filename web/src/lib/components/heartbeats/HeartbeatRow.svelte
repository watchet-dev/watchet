<script lang="ts">
	// One heartbeat row (S10-UI-1): status, name, schedule, last ping, next due and 30-day uptime.
	// The name link stretches over the row, so the whole row opens the heartbeat.
	import BellOff from '@lucide/svelte/icons/bell-off';
	import type { Heartbeat } from '#lib/api/types/heartbeats.js';
	import { isMuted } from '#lib/components/common/mute.js';
	import RowCheck from '#lib/components/groups/RowCheck.svelte';
	import type { SelectCtx } from '#lib/components/groups/selection.js';
	import StatusDot from '#lib/components/common/StatusDot.svelte';
	import * as Table from '#lib/components/ui/table/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatStamp, timeAgo } from '#lib/utils/time.js';
	import { heartbeatTone, scheduleText, uptimePct } from './format.js';

	type Props = { heartbeat: Heartbeat; href: string; select?: SelectCtx };
	let { heartbeat: h, href, select }: Props = $props();
	const edge = $derived(h.status === 'down' ? 'shadow-[inset_3px_0_var(--color-danger)]' : '');
	const muted = $derived(isMuted(h.muted_until_ms));
</script>

<Table.Row class="group relative tabular-nums">
	{#if select}
		<Table.Cell class="w-10 {edge}"><RowCheck ctx={select} id={h.id} name={h.name} /></Table.Cell>
	{/if}
	<Table.Cell class="w-7 {select ? '' : edge}">
		<StatusDot tone={heartbeatTone[h.status]} pulse label={t(`heartbeats.status.${h.status}`)} />
	</Table.Cell>
	<Table.Cell class="max-w-0">
		<a {href} class="block truncate leading-5 font-semibold after:absolute after:inset-0">
			{h.name}
			{#if muted}<BellOff
					class="ml-1 inline size-3.5 text-text-muted"
					aria-label={t('common.mute.muted')}
				/>{/if}
		</a>
		<span class="block text-[0.6875rem] leading-4 text-text-muted">
			{t(`heartbeats.status.${h.status}`)}
		</span>
	</Table.Cell>
	<Table.Cell class="truncate text-text-secondary" title={scheduleText(h)}>
		<span class={h.schedule_kind === 'cron' ? 'font-mono text-xs' : ''}>{scheduleText(h)}</span>
	</Table.Cell>
	<Table.Cell class="text-text-tertiary" title={formatStamp(h.last_ping_ms)}>
		{#if h.last_ping_ms != null && h.last_ping_kind}
			<span class:text-danger={h.last_ping_kind === 'fail'}>
				{t(`heartbeats.kind.${h.last_ping_kind}`)}
			</span>
			· {timeAgo(h.last_ping_ms, Date.now(), 'short')}
		{:else}{t('heartbeats.never')}{/if}
	</Table.Cell>
	<Table.Cell class="text-right text-text-tertiary" title={formatStamp(h.next_due_ms)}>
		{h.next_due_ms != null ? timeAgo(h.next_due_ms, Date.now(), 'short') : '—'}
	</Table.Cell>
	<Table.Cell class="text-right">
		{#if h.uptime['30d'] == null}<span class="text-text-muted">—</span>
		{:else}{uptimePct(h.uptime['30d'])}<span class="ml-0.5 text-text-muted">%</span>{/if}
	</Table.Cell>
</Table.Row>
