<script lang="ts">
	// One row of the issue table (mockup L): level bar, exception type with a New/Regressed tag,
	// "project · message" in mono, events, users, 24 h sparkline, first and last seen. Long text is
	// cut, never widened: the table is fixed-width.
	import type { Histogram, Issue } from '#lib/api/types/errors.js';
	import { ws } from '#lib/api/http.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Badge from '#lib/components/common/StatusBadge.svelte';
	import Sparkline from '#lib/components/common/Sparkline.svelte';
	import { ago, levelTone } from './format.js';
	import { issueTag, splitTitle } from './logic.js';
	import { tones } from '#lib/components/common/styles.js';
	import { formatNumber } from '#lib/utils/format.js';
	import { formatStamp } from '#lib/utils/time.js';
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
	const title = $derived(splitTitle(issue.title));
	const tag = $derived(issueTag(issue));
	const sub = $derived(
		[project, title.message || issue.culprit || t(`errors.level.${issue.level}`)]
			.filter(Boolean)
			.join(' · ')
	);
</script>

<Table.Row class="group relative">
	{#if selectable}
		<Table.Cell>
			<div class="relative z-10 flex">
				<Checkbox
					aria-label={t('errors.table.select', { title: issue.title })}
					checked={selected}
					onCheckedChange={(v: boolean) => onselect(v)}
				/>
			</div>
		</Table.Cell>
	{/if}
	<Table.Cell class="pr-0">
		<span
			class="block h-7.5 w-0.75 rounded-xs {tones[tone].fill}"
			title={t(`errors.level.${issue.level}`)}
		></span>
	</Table.Cell>
	<Table.Cell class="max-w-0">
		<!-- The title link stretches over the row (whole-row click). -->
		<a
			href={ws(slug, `/errors/issues/${issue.id}`)}
			class="flex min-w-0 items-center gap-2 after:absolute after:inset-0"
			title={issue.title}
		>
			<span class="truncate text-sm leading-5 font-semibold">{title.type}</span>
			{#if tag === 'regressed'}
				<Badge dot={false} tone="warning">{t('errors.status.regressed')}</Badge>
			{:else if tag === 'new'}
				<Badge dot={false} tone="info">{t('errors.tag.new')}</Badge>
			{:else if issue.status !== 'unresolved'}
				<Badge dot={false} tone={issue.status === 'resolved' ? 'success' : 'neutral'}>
					{t(`errors.status.${issue.status}`)}
				</Badge>
			{/if}
		</a>
		<div class="truncate font-mono text-xs leading-5 text-text-muted">{sub}</div>
	</Table.Cell>
	<Table.Cell class="text-right">{formatNumber(issue.event_count)}</Table.Cell>
	<Table.Cell class="text-right">{formatNumber(issue.user_count)}</Table.Cell>
	<Table.Cell>
		{#if spark}
			<Sparkline values={spark.n} width={128} height={28} label={t('errors.table.last24')} />
		{:else}
			<div class="h-7 w-32 animate-pulse rounded-xs bg-track"></div>
		{/if}
	</Table.Cell>
	<Table.Cell class="text-right text-text-tertiary">
		<time
			datetime={new Date(issue.first_seen_ms).toISOString()}
			title={formatStamp(issue.first_seen_ms)}
		>
			{ago(issue.first_seen_ms)}
		</time>
	</Table.Cell>
	<Table.Cell class="text-right text-text-tertiary">
		<time
			datetime={new Date(issue.last_seen_ms).toISOString()}
			title={formatStamp(issue.last_seen_ms)}
		>
			{ago(issue.last_seen_ms)}
		</time>
	</Table.Cell>
</Table.Row>
