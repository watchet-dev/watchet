<script lang="ts">
	// Storage use against the budget, issues against the cap, stored counts and events the hub
	// dropped (by reason).
	import type { ProjectDetail } from '#lib/api/types/errors.js';
	import Meter from '#lib/components/common/Meter.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatBytes } from '#lib/utils/bytes.js';
	import { formatNumber } from '#lib/utils/format.js';
	import { card } from '#lib/components/common/styles.js';

	type Props = { project: ProjectDetail };
	let { project }: Props = $props();

	const budget = $derived(project.storage_budget_mb * 1024 * 1024);
	// A stored event has at most 64 KiB (S4-NRM-8): above this the next one may push others out.
	const full = $derived(project.stored_bytes > budget - 64 * 1024);
	const pct = $derived(Math.min(100, Math.round((project.stored_bytes / budget) * 100)));
	// Past the cap new kinds of error go to the project's fallback issue (S4-ISS-3).
	const issuePct = $derived(Math.round((project.usage.issues / project.max_issues) * 100));
	const drops = $derived(
		(['rate', 'size', 'invalid', 'flood', 'budget'] as const).map((k) => ({
			k,
			n: project.dropped[k]
		}))
	);
</script>

<section class="{card} space-y-4 p-5">
	<h2 class="font-semibold">{t('errors.usage.title')}</h2>
	<div>
		<div class="mb-1.5 flex justify-between text-sm">
			<span class="tabular-nums">{formatBytes(project.stored_bytes)}</span>
			<span class="text-text-tertiary">
				{t('errors.usage.of', { budget: formatBytes(budget), pct })}
			</span>
		</div>
		<div class="h-1.5 overflow-hidden rounded-full bg-track">
			<div
				class="h-full rounded-full {pct >= 90
					? 'bg-danger'
					: pct >= 75
						? 'bg-warning'
						: 'bg-brand-blue'}"
				style:width="{pct}%"
			></div>
		</div>
		{#if full || project.usage.hub_full}
			<p class="mt-1.5 text-xs text-text-secondary">
				{t(full ? 'errors.usage.full' : 'errors.usage.hub_full')}
			</p>
		{/if}
	</div>
	<Meter
		label={t('errors.usage.issue_cap')}
		value={issuePct}
		detail={t('errors.usage.issue_cap_of', {
			n: formatNumber(project.usage.issues),
			max: formatNumber(project.max_issues)
		})}
	/>
	<dl class="grid grid-cols-3 gap-3 text-sm">
		{#each [['events', project.usage.events], ['issues', project.usage.issues], ['unresolved', project.usage.unresolved]] as const as [k, n] (k)}
			<div>
				<dt class="text-xs text-text-tertiary">{t(`errors.usage.${k}`)}</dt>
				<dd class="tabular-nums">{formatNumber(n)}</dd>
			</div>
		{/each}
	</dl>
	<div>
		<h3 class="mb-1.5 text-xs font-medium text-text-secondary">{t('errors.usage.dropped')}</h3>
		<dl class="flex flex-wrap justify-between gap-x-3 gap-y-2 text-sm">
			{#each drops as d (d.k)}
				<div>
					<dt class="text-xs text-text-tertiary">{t(`errors.usage.dropped.${d.k}`)}</dt>
					<dd class="tabular-nums {d.n ? 'text-warning' : ''}">{formatNumber(d.n)}</dd>
				</div>
			{/each}
		</dl>
	</div>
</section>
