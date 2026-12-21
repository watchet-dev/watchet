<script lang="ts">
	// Issue header: breadcrumb, level and status, title, culprit, status details and environments,
	// tag chips of the event on screen, actions, and the facts strip (events, users, first/last
	// seen, releases).
	import BackLink from '#lib/components/common/BackLink.svelte';
	import ChevronRight from '@lucide/svelte/icons/chevron-right';
	import { ws } from '#lib/api/http.js';
	import type { EventDetail, Issue, IssuePatch } from '#lib/api/types/errors.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Badge from '#lib/components/common/StatusBadge.svelte';
	import { ago, levelTone } from './format.js';
	import { formatNumber } from '#lib/utils/format.js';
	import { formatDateTime, formatDay } from '#lib/utils/time.js';
	import IssueActions from './IssueActions.svelte';
	import IssueState from './IssueState.svelte';
	import { card } from '#lib/components/common/styles.js';

	type Props = {
		slug: string;
		issue: Issue;
		projectName?: string;
		detail: EventDetail | null;
		canWrite: boolean;
		onpatch: (b: IssuePatch) => Promise<void>;
		ondelete: () => Promise<void>;
	};
	let { slug, issue, projectName, detail, canWrite, onpatch, ondelete }: Props = $props();

	const value = $derived(detail?.exceptions?.at(-1)?.value ?? detail?.message ?? '');
	const chips = $derived.by(() => {
		const all: [string, string | undefined][] = [
			['release', detail?.release],
			['env', detail?.environment],
			['server', detail?.server_name],
			['url', detail?.request?.url]
		];
		return all.filter((c): c is [string, string] => !!c[1]);
	});
	const facts = $derived([
		{ v: formatNumber(issue.event_count), k: t('errors.facts.events') },
		{ v: formatNumber(issue.user_count), k: t('errors.facts.users') },
		{
			v: formatDay(issue.first_seen_ms),
			k: t('errors.facts.first_seen'),
			title: formatDateTime(issue.first_seen_ms)
		},
		{
			v: ago(issue.last_seen_ms),
			k: t('errors.facts.last_seen'),
			title: formatDateTime(issue.last_seen_ms)
		},
		{ v: issue.first_release || '—', k: t('errors.facts.first_release') },
		{ v: issue.last_release || '—', k: t('errors.facts.last_release') }
	]);
	const statusTone = $derived(issue.status === 'resolved' ? 'success' : 'neutral');
</script>

<header class="space-y-5">
	<nav class="flex items-center gap-1.5 text-sm text-text-tertiary">
		<a href={ws(slug, '/errors')} class="hover:text-text-primary">{t('errors.title')}</a>
		{#if projectName}
			<ChevronRight class="size-3.5" />
			<a href={ws(slug, `/errors/${issue.project_id}`)} class="hover:text-text-primary">
				{projectName}
			</a>
		{/if}
	</nav>
	<div class="flex flex-wrap items-start gap-6">
		<div class="min-w-48 flex-1 space-y-2">
			<div class="flex items-center gap-2">
				<Badge dot={false} tone={levelTone(issue.level)}>{t(`errors.level.${issue.level}`)}</Badge>
				<Badge dot={false} tone={statusTone}>{t(`errors.status.${issue.status}`)}</Badge>
				{#if issue.regression_count}
					<Badge dot={false} tone="warning">
						{t('errors.facts.regressions', { n: issue.regression_count })}
					</Badge>
				{/if}
			</div>
			<div class="flex items-start gap-2">
				<BackLink href={ws(slug, `/errors/${issue.project_id}`)} />
				<h1 class="min-w-0 text-2xl font-semibold wrap-anywhere">{issue.title}</h1>
			</div>
			{#if value && value !== issue.title}<p class="wrap-anywhere text-text-secondary">
					{value}
				</p>{/if}
			{#if issue.culprit}<p class="font-mono text-sm wrap-anywhere text-text-tertiary">
					{issue.culprit}
				</p>{/if}
			<IssueState {issue} />
		</div>
		<IssueActions {issue} {canWrite} {onpatch} {ondelete} />
	</div>
	{#if chips.length}
		<ul class="flex flex-wrap gap-2">
			{#each chips as [k, v] (k)}
				<li
					class="flex h-7 items-center overflow-hidden rounded-sm border border-border-default font-mono text-xs"
				>
					<span class="border-r border-border-default px-2 text-text-tertiary">
						{t(`errors.chip.${k}`)}
					</span>
					<span class="max-w-80 truncate px-2">{v}</span>
				</li>
			{/each}
		</ul>
	{/if}
	<dl class="{card} grid grid-cols-6 divide-x divide-border-subtle">
		{#each facts as f (f.k)}
			<div class="flex min-w-0 flex-col-reverse px-5 py-4" title={f.title}>
				<dt class="text-sm text-text-tertiary">{f.k}</dt>
				<dd class="truncate text-lg font-medium tabular-nums">{f.v}</dd>
			</div>
		{/each}
	</dl>
</header>
