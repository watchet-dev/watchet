<script lang="ts">
	// One incident of a workspace, or of the hub with `slug` null: source and kind, last reason, when
	// it started (with its event count and last event when it repeated), how long it lasted, and its
	// ack state. A workspace row opens the incident's page
	// (the hub has none); the source links to its own page when the hub gave a same-origin SPA path.
	import { goto } from '$app/navigation';
	import { ws } from '#lib/api/http.js';
	import type { Incident } from '#lib/api/types/notifications.js';
	import AckButton from '#lib/components/common/AckButton.svelte';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import IssueTip from './IssueTip.svelte';
	import * as Table from '#lib/components/ui/table/index.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { formatDurationShort } from '#lib/utils/format.js';
	import { formatStamp, recentTime } from '#lib/utils/time.js';
	import { componentLabel } from '../admin/health.js';
	import { kindLabel } from '../notifications/kinds.js';
	import { sourceIcon } from '../overview/source.js';
	import { severityTone } from '../overview/summary.js';
	import { reasonText } from '../sites/conditions.js';

	type Props = {
		slug: string | null;
		incident: Incident;
		canWrite: boolean;
		now: number;
		onacked: () => void;
	};
	let { slug, incident: x, canWrite, now, onacked }: Props = $props();

	const reason = $derived(reasonText(x.last_reason || x.cause));
	const open = $derived(x.state === 'open');
	const Icon = $derived(sourceIcon(x.source_type));
	const href = $derived(x.url.startsWith('/') && !x.url.startsWith('//') ? x.url : undefined);
	const sevTone = $derived(severityTone(x.severity));
	const own = $derived(
		slug === null ? undefined : ws(slug, `/incidents/${encodeURIComponent(x.id)}`)
	);
	// The whole row opens the incident; the kind line stays its link for keyboard and middle click,
	// and clicks on a link or the ack button keep their own action.
	function handleRowClick(e: MouseEvent) {
		if (!own || (e.target instanceof Element && e.target.closest('a, button'))) return;
		void goto(own);
	}
</script>

<Table.Row class={own ? 'cursor-pointer' : undefined} onclick={handleRowClick}>
	<Table.Cell>
		{#if open}<StatusBadge tone={sevTone}>{t('incidents.state.open')}</StatusBadge>
		{:else}<StatusBadge tone="ok">{t('incidents.state.resolved')}</StatusBadge>{/if}
	</Table.Cell>
	<Table.Cell class="max-w-0">
		<div class="flex items-center gap-2">
			<Icon class="size-4 shrink-0 text-text-tertiary" />
			{#if href}<a {href} class="truncate font-medium hover:underline">{x.source_name}</a>
			{:else}<span class="truncate font-medium">{x.source_name}</span>{/if}
		</div>
		<div class="truncate text-xs text-text-tertiary">
			{#if own}<a href={own} class="hover:text-text-primary hover:underline">
					{kindLabel(x.kind)}
				</a>{:else}{kindLabel(x.kind)}{/if}{#if x.kind === 'hub_health' && x.detail_id}
				· {componentLabel(x.detail_id)}
			{:else if x.detail_id}<span class="font-mono">
					· {x.detail_id}
				</span>{/if}
		</div>
	</Table.Cell>
	{#if slug !== null && x.source_type === 'error_project' && x.detail_id}
		<Table.Cell class="max-w-0 text-text-secondary">
			<IssueTip
				{slug}
				issueId={x.detail_id}
				reason={x.last_reason || x.cause}
				class="block truncate"
			>
				{x.last_reason || x.cause || '—'}
			</IssueTip>
		</Table.Cell>
	{:else}
		<Table.Cell class="max-w-0 truncate text-text-secondary" title={reason}>
			{reason || '—'}
		</Table.Cell>
	{/if}
	<Table.Cell class="text-text-tertiary tabular-nums" title={formatStamp(x.started_ms)}>
		{formatStamp(x.started_ms)}
		{#if x.event_count > 1}
			<div class="text-xs" title={formatStamp(x.last_seen_ms)}>
				{tn('incidents.events_seen', x.event_count, { time: recentTime(x.last_seen_ms, now) })}
			</div>
		{/if}
	</Table.Cell>
	<Table.Cell class="text-right tabular-nums">
		{x.point ? '—' : formatDurationShort((x.resolved_ms ?? now) - x.started_ms)}
	</Table.Cell>
	<Table.Cell class="text-right">
		{#if x.acked}<span
				class="text-text-tertiary"
				title={x.acked_by ? t('incidents.acked_by_telegram', { who: x.acked_by }) : undefined}
			>
				{t('incidents.acked')}
			</span>
		{:else if canWrite && !x.point}<AckButton {slug} id={x.id} {onacked} />
		{:else}<span class="text-text-tertiary">—</span>{/if}
	</Table.Cell>
</Table.Row>
