<script lang="ts">
	import { cn } from '#lib/utils.js';
	import { toneTile } from '#lib/components/common/styles.js';
	// "Problems now": open incidents, critical first, durations ticking; calm state otherwise.
	import Check from '@lucide/svelte/icons/check';
	import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
	import type { Summary } from '#lib/api/types/overview.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import ProblemRow from './ProblemRow.svelte';
	import { unreadParts } from './summary.js';

	type Props = { summary: Summary; now: number };
	let { summary, now }: Props = $props();

	const problems = $derived(summary.problems);
	// A part nobody could read may hold trouble the incidents do not show yet.
	const unread = $derived(unreadParts(summary).length > 0);
	const critical = $derived(problems.filter((p) => p.severity === 'critical').length);

	// One clause per module the workspace has, e.g. "9 sites up, 4 servers online, backups on schedule".
	const calm = $derived.by(() => {
		const parts: string[] = [];
		const { sites, servers, backups, errors } = summary;
		if (sites?.total) parts.push(tn('overview.calm.sites', sites.up));
		if (servers?.total) parts.push(tn('overview.calm.servers', servers.online));
		if (backups?.jobs) parts.push(t('overview.calm.backups'));
		if (errors) parts.push(tn('overview.calm.errors', errors.unresolved));
		return parts.join(', ');
	});
</script>

<section class="overflow-hidden rounded-xl border border-border-subtle bg-surface">
	<header class="flex items-center gap-4 px-6 py-5">
		{#if problems.length}
			<div
				class={cn(
					'flex size-12 shrink-0 items-center justify-center rounded-full',
					toneTile('danger')
				)}
			>
				<TriangleAlert class="size-5" />
			</div>
			<div class="min-w-0">
				<h2 class="text-xl leading-7 font-semibold tracking-[-0.015em]">
					{tn('overview.problems.title', problems.length)}
				</h2>
				<p class="text-[0.8125rem] leading-5 text-text-secondary">
					{critical
						? tn('overview.problems.critical', critical)
						: t('overview.problems.none_critical')}
				</p>
			</div>
		{:else}
			<div
				class={cn(
					'flex size-12 shrink-0 items-center justify-center rounded-full',
					toneTile('success')
				)}
			>
				<Check class="size-5" />
			</div>
			<div class="min-w-0">
				<h2 class="text-xl leading-7 font-semibold tracking-[-0.015em]">
					{t(unread ? 'overview.calm.no_problems' : 'overview.calm.title')}
				</h2>
				{#if calm}
					<p class="text-[0.8125rem] leading-5 text-text-secondary">{calm}.</p>
				{/if}
			</div>
		{/if}
	</header>
	{#if problems.length}
		<ul>
			{#each problems as p (p.incident_id)}
				<ProblemRow problem={p} {now} />
			{/each}
		</ul>
	{/if}
</section>
