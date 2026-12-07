<script lang="ts">
	// One row of the issue table: level bar, title, culprit, counts, 24 h sparkline, seen times, status.
	import type { Histogram, Issue } from '#lib/api/types/errors.js';
	import { ws } from '#lib/api/http.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Badge from './Badge.svelte';
	import Bars from './Bars.svelte';
	import { TONE_BAR, ago, dateTime, levelTone, num } from './format.js';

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

<tr class="border-t border-border-subtle transition-colors hover:bg-fill-hover">
	{#if selectable}
		<td class="w-10 pl-4">
			<input
				type="checkbox"
				class="size-4 cursor-pointer accent-brand-blue"
				aria-label={t('errors.table.select', { title: issue.title })}
				checked={selected}
				onchange={(e) => onselect(e.currentTarget.checked)}
			/>
		</td>
	{/if}
	<td class="py-3 pr-4 pl-3">
		<div class="flex min-w-0 gap-3">
			<span
				class="w-0.5 shrink-0 self-stretch rounded-full {TONE_BAR[tone]}"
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
	</td>
	<td class="px-3 text-right tabular-nums">{num(issue.event_count)}</td>
	<td class="px-3 text-right tabular-nums">{num(issue.user_count)}</td>
	<td class="w-36 px-3">
		{#if spark}
			<Bars hist={spark} compact label={t('errors.table.last24')} />
		{:else}
			<div class="h-7 animate-pulse rounded-xs bg-track"></div>
		{/if}
	</td>
	<td class="px-3 text-right text-sm whitespace-nowrap text-text-secondary">
		<time
			datetime={new Date(issue.last_seen_ms).toISOString()}
			title={dateTime(issue.last_seen_ms)}
		>
			{ago(issue.last_seen_ms)}
		</time>
		<div class="text-xs text-text-muted" title={dateTime(issue.first_seen_ms)}>
			{t('errors.table.first', { ago: ago(issue.first_seen_ms) })}
		</div>
	</td>
	<td class="pr-4 pl-3 text-right">
		{#if issue.regressed_ms && issue.status === 'unresolved'}
			<Badge tone="warning">{t('errors.status.regressed')}</Badge>
		{:else}
			<Badge tone={issue.status === 'resolved' ? 'success' : 'neutral'}>
				{t(`errors.status.${issue.status}`)}
			</Badge>
		{/if}
	</td>
</tr>
