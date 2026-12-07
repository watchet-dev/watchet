<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.js';
	import StatTile from './StatTile.svelte';
	import { num } from './format.js';
	import type { Summary } from './metrics.js';

	type Props = { s: Summary; diskLimit: number | null };
	let { s, diskLimit }: Props = $props();
	const healthy = $derived(s.online);
	const diskWarn = $derived(s.fullest != null && diskLimit != null && s.fullest.pct > diskLimit);
</script>

<div class="grid grid-cols-4 gap-4">
	<StatTile
		label={t('servers.tile.healthy')}
		value={String(healthy)}
		unit={t('servers.tile.of', { n: s.total })}
		tone={s.offline ? 'danger' : healthy === s.total && s.total > 0 ? 'success' : 'default'}
	>
		{#snippet sub()}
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
		{/snippet}
	</StatTile>
	<StatTile
		label={t('servers.tile.avg_cpu')}
		value={num(s.avgCpu)}
		unit={s.avgCpu == null ? '' : '%'}
	>
		{#snippet sub()}{t('servers.tile.now')}{/snippet}
	</StatTile>
	<StatTile
		label={t('servers.tile.fullest_disk')}
		value={num(s.fullest?.pct)}
		unit={s.fullest ? '%' : ''}
		tone={diskWarn ? 'warning' : 'default'}
	>
		{#snippet sub()}{s.fullest?.name ?? '—'}{/snippet}
	</StatTile>
	<StatTile
		label={t('servers.tile.agents')}
		value={String(s.current)}
		unit={t('servers.tile.current')}
	>
		{#snippet sub()}
			{#if s.outdated}
				<span class="text-info">{t('servers.tile.n_outdated', { n: s.outdated })}</span>
			{:else}
				{t('servers.tile.none_outdated')}
			{/if}
		{/snippet}
	</StatTile>
</div>
