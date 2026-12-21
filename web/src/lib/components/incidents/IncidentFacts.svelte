<script lang="ts">
	// The facts of one incident (stage-1 `GET /incidents/{id}`): source, kind, severity, times,
	// events, value, the rule that opened it and its ack state, with who pressed Acknowledge in
	// Telegram (S16-UI-3).
	import { ws } from '#lib/api/http.js';
	import type { Incident, Rule } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatDurationShort, formatNumber } from '#lib/utils/format.js';
	import { formatStamp } from '#lib/utils/time.js';
	import { kindLabel, sourceLabel, thresholdUnit } from '../notifications/kinds.js';

	type Props = { slug: string; x: Incident; rule: Rule | undefined; now: number };
	let { slug, x, rule, now }: Props = $props();

	const sourceHref = $derived(x.url.startsWith('/') && !x.url.startsWith('//') ? x.url : undefined);
	const issueHref = $derived(
		x.source_type === 'error_project' && x.detail_id
			? ws(slug, `/errors/issues/${encodeURIComponent(x.detail_id)}`)
			: undefined
	);
</script>

{#snippet fact(name: string, value: string, href?: string, mono = false)}
	<div class="min-w-0">
		<dt class="text-xs text-text-tertiary">{name}</dt>
		<dd class={['mt-0.5 text-sm break-words tabular-nums', mono && 'font-mono']}>
			{#if href}<a {href} class="text-link hover:underline">{value}</a>{:else}{value}{/if}
		</dd>
	</div>
{/snippet}

<dl class="grid grid-cols-4 gap-x-6 gap-y-4">
	{@render fact(t('incidents.col.source'), x.source_name || '—', sourceHref)}
	{@render fact(t('incidents.detail.source_type'), sourceLabel(x.source_type))}
	{@render fact(t('incidents.detail.kind'), kindLabel(x.kind))}
	{@render fact(t('incidents.detail.severity'), t(`incidents.severity.${x.severity}`))}
	{@render fact(t('incidents.col.started'), formatStamp(x.started_ms))}
	{@render fact(t('incidents.detail.last_seen'), formatStamp(x.last_seen_ms))}
	{@render fact(
		t('incidents.state.resolved'),
		x.resolved_ms ? formatStamp(x.resolved_ms) : x.point ? '—' : t('incidents.detail.ongoing')
	)}
	{@render fact(
		t('incidents.col.duration'),
		x.point ? '—' : formatDurationShort((x.resolved_ms ?? now) - x.started_ms)
	)}
	{@render fact(t('incidents.detail.events'), formatNumber(x.event_count))}
	{@render fact(
		t('incidents.detail.value'),
		x.value == null
			? '—'
			: `${formatNumber(x.value, Number.isInteger(x.value) ? 0 : 1)}${thresholdUnit(x.kind)}`
	)}
	{@render fact(
		t('incidents.detail.rule'),
		x.rule_id ? (rule?.name ?? '—') : t('incidents.detail.no_rule'),
		rule ? ws(slug, '/notifications?tab=rules') : undefined
	)}
	{@render fact(
		t('incidents.col.ack'),
		x.acked_by
			? t('incidents.acked_by_telegram', { who: x.acked_by })
			: x.acked
				? t('incidents.acked')
				: t('incidents.detail.not_acked')
	)}
	{#if issueHref}
		{@render fact(t('incidents.detail.issue'), x.detail_id, issueHref, true)}
	{:else if x.detail_id}
		{@render fact(t('incidents.detail.detail'), x.detail_id, undefined, true)}
	{/if}
</dl>
