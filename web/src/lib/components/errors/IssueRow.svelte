<script lang="ts">
	// One row of the issue table: level bar, title, culprit, counts, 24 h sparkline, seen times, status.
	import type { Histogram, Issue } from '#lib/api/types/errors.js';
	import { ws } from '#lib/api/http.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Badge from '#lib/components/common/StatusBadge.svelte';
	import Bars from './Bars.svelte';
	import { ago, levelTone } from './format.js';
	import { tones } from '#lib/components/common/styles.js';
	import { formatNumber } from '#lib/utils/format.js';
	import { formatDateTime } from '#lib/utils/time.js';
	import { Checkbox } from '#lib/components/ui/checkbox/index.js';
	import * as Table from '#lib/components/ui/table/index.js';

	type Props = {
		slug: string;
		issue: Issue;
		project?: string;
		spark?: Histogram;
		selectable: boolean;
		selected: boolean;
		onselect: (on: boolean) => void;
	};
	let { slug, issue, project, spark, selectable, selected, onselect }: Props = $props();
	const tone = $derived(levelTone(issue.level));
</script>

<Table.Row class="transition-colors">
	{#if selectable}
		<Table.Cell class="w-10">
			<Checkbox
				aria-label={t('errors.table.select', { title: issue.title })}
				checked={selected}
				onCheckedChange={(v: boolean) => onselect(v)}
			/>
		</Table.Cell>
	{/if}
	<Table.Cell>
		<div class="flex min-w-0 gap-3">
			<span
				class="w-0.5 shrink-0 self-stretch rounded-full {tones[tone].fill}"
				title={t(`errors.level.${issue.level}`)}
			></span>
			<div class="min-w-0">
				<a
					href={ws(slug, `/errors/issues/${issue.id}`)}
					class="block truncate font-medium hover:underline"
				>
					{issue.title}
				</a>
				<div class="truncate font-mono text-xs text-text-tertiary">
					{#if project}{project} ·
					{/if}{issue.culprit || t(`errors.level.${issue.level}`)}
				</div>
			</div>
		</div>
	</Table.Cell>
	<Table.Cell class="text-right tabular-nums">{formatNumber(issue.event_count)}</Table.Cell>
	<Table.Cell class="text-right tabular-nums">{formatNumber(issue.user_count)}</Table.Cell>
	<Table.Cell class="w-36">
		{#if spark}
			<Bars hist={spark} compact label={t('errors.table.last24')} />
		{:else}
			<div class="h-7 animate-pulse rounded-xs bg-track"></div>
		{/if}
	</Table.Cell>
	<Table.Cell class="text-right whitespace-nowrap text-text-secondary">
		<time
			datetime={new Date(issue.last_seen_ms).toISOString()}
			title={formatDateTime(issue.last_seen_ms)}
		>
			{ago(issue.last_seen_ms)}
		</time>
		<div class="text-xs text-text-muted" title={formatDateTime(issue.first_seen_ms)}>
			{t('errors.table.first', { ago: ago(issue.first_seen_ms) })}
		</div>
	</Table.Cell>
	<Table.Cell class="text-right">
		{#if issue.regressed_ms && issue.status === 'unresolved'}
			<Badge dot={false} tone="warning">{t('errors.status.regressed')}</Badge>
		{:else}
			<Badge dot={false} tone={issue.status === 'resolved' ? 'success' : 'neutral'}>
				{t(`errors.status.${issue.status}`)}
			</Badge>
		{/if}
	</Table.Cell>
</Table.Row>
