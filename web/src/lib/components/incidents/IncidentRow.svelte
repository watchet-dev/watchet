<script lang="ts">
	// One workspace incident: source and kind, last reason, when it started and how long it lasted,
	// and its ack state. The source links to its page when the hub gave a same-origin SPA path.
	import type { Incident } from '#lib/api/types/notifications.js';
	import AckButton from '#lib/components/common/AckButton.svelte';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import * as Table from '#lib/components/ui/table/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatDurationShort } from '#lib/utils/format.js';
	import { formatStamp } from '#lib/utils/time.js';
	import { kindLabel } from '../notifications/kinds.js';
	import { sourceIcon } from '../overview/source.js';

	type Props = {
		slug: string;
		incident: Incident;
		canWrite: boolean;
		now: number;
		onacked: () => void;
	};
	let { slug, incident: x, canWrite, now, onacked }: Props = $props();

	const open = $derived(x.state === 'open');
	const Icon = $derived(sourceIcon(x.source_type));
	const href = $derived(x.url.startsWith('/') && !x.url.startsWith('//') ? x.url : undefined);
	const sevTone = $derived(
		x.severity === 'critical' ? 'danger' : x.severity === 'warning' ? 'warning' : 'info'
	);
</script>

<Table.Row>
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
			{kindLabel(x.kind)}{#if x.detail_id}<span class="font-mono"> · {x.detail_id}</span>{/if}
		</div>
	</Table.Cell>
	<Table.Cell class="max-w-0 truncate text-text-secondary" title={x.last_reason || x.cause}>
		{x.last_reason || x.cause || '—'}
	</Table.Cell>
	<Table.Cell class="text-text-tertiary tabular-nums" title={formatStamp(x.started_ms)}>
		{formatStamp(x.started_ms)}
	</Table.Cell>
	<Table.Cell class="text-right tabular-nums">
		{x.point ? '—' : formatDurationShort((x.resolved_ms ?? now) - x.started_ms)}
	</Table.Cell>
	<Table.Cell class="text-right">
		{#if x.acked}<span class="text-text-tertiary">{t('incidents.acked')}</span>
		{:else if canWrite && !x.point}<AckButton {slug} id={x.id} {onacked} />
		{:else}<span class="text-text-tertiary">—</span>{/if}
	</Table.Cell>
</Table.Row>
