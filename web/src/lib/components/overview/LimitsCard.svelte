<script lang="ts">
	// Workspace limits on the overview: what the workspace uses of each quota the hub admin set, both from the
	// dashboard summary (`workspace.limits` and `usage`).
	import Meter from '#lib/components/common/Meter.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatBytes } from '#lib/utils/bytes.js';
	import { formatNumber } from '#lib/utils/format.js';
	import { quotaRows, type QuotaRow } from './limits.js';

	type Props = {
		limits: Record<string, number>;
		usage: Record<string, number>;
	};
	let { limits, usage }: Props = $props();

	const rows = $derived(quotaRows(limits, usage));
	const amount = (r: QuotaRow, n: number) => (r.bytes ? formatBytes(n) : formatNumber(n));
</script>

{#if rows.length}
	<section class="rounded-xl border border-border-subtle bg-surface p-5">
		<h2 class="text-[0.9375rem] leading-6 font-semibold">{t('overview.limits.title')}</h2>
		<p class="mt-0.5 text-[0.8125rem] leading-5 text-text-tertiary">{t('overview.limits.text')}</p>
		<div class="mt-4 space-y-3">
			{#each rows as r (r.key)}
				<Meter
					label={t(`common.quota.${r.key}`)}
					value={r.pct}
					detail={r.used == null
						? '—'
						: t('overview.limits.of', { used: amount(r, r.used), limit: amount(r, r.limit) })}
				/>
			{/each}
		</div>
	</section>
{/if}
