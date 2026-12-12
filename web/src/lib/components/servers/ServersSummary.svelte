<script lang="ts">
	import StatCard from '#lib/components/common/StatCard.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { num } from './format.js';
	import type { Summary } from './metrics.js';

	type Props = { s: Summary; diskLimit: number | null };
	let { s, diskLimit }: Props = $props();
	const healthy = $derived(s.online);
	const diskWarn = $derived(s.fullest != null && diskLimit != null && s.fullest.pct > diskLimit);
</script>

<div class="grid grid-cols-4 gap-4">
	<StatCard
		label={t('servers.tile.healthy')}
		value={healthy}
		unit={t('servers.tile.of', { n: s.total })}
		tone={s.offline ? 'danger' : healthy === s.total && s.total > 0 ? 'ok' : undefined}
	>
		<div class="mt-1.5 truncate text-xs leading-5.5 text-text-muted">
			{#if s.offline || s.pending}
				<span class={s.offline ? 'text-danger' : ''}>
					{[
						s.offline ? t('servers.tile.n_offline', { n: s.offline }) : '',
						s.pending ? t('servers.tile.n_pending', { n: s.pending }) : ''
					]
						.filter(Boolean)
						.join(', ')}
				</span>
			{:else}
				{t('servers.tile.all_reporting')}
			{/if}
		</div>
	</StatCard>
	<StatCard
		label={t('servers.tile.avg_cpu')}
		value={num(s.avgCpu)}
		unit={s.avgCpu == null ? undefined : '%'}
		note={t('servers.tile.now')}
	/>
	<StatCard
		label={t('servers.tile.fullest_disk')}
		value={num(s.fullest?.pct)}
		unit={s.fullest ? '%' : undefined}
		tone={diskWarn ? 'warning' : undefined}
		note={s.fullest?.name ?? '—'}
	/>
	<StatCard label={t('servers.tile.agents')} value={s.current} unit={t('servers.tile.current')}>
		<div class="mt-1.5 truncate text-xs leading-5.5 text-text-muted">
			{#if s.outdated}
				<span class="text-info">{t('servers.tile.n_outdated', { n: s.outdated })}</span>
			{:else}
				{t('servers.tile.none_outdated')}
			{/if}
		</div>
	</StatCard>
</div>
