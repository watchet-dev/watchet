<script lang="ts">
	// Uptime tiles of a heartbeat (24 h, 7 d, 30 d; S10-ST-7) and the last run's duration.
	import type { Heartbeat, UptimeWindow } from '#lib/api/types/heartbeats.js';
	import StatCard from '#lib/components/common/StatCard.svelte';
	import { duration } from '#lib/components/sites/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { uptimePct } from './format.js';

	type Props = { heartbeat: Heartbeat };
	let { heartbeat }: Props = $props();
	const WINDOWS: UptimeWindow[] = ['24h', '7d', '30d'];
</script>

<div class="grid grid-cols-4 gap-4">
	{#each WINDOWS as w (w)}
		{@const v = heartbeat.uptime[w]}
		<StatCard
			label={t(`heartbeats.uptime.${w}`)}
			value={uptimePct(v)}
			unit={v != null ? '%' : undefined}
			note={v == null ? t('heartbeats.uptime.none') : undefined}
		/>
	{/each}
	<StatCard
		label={t('heartbeats.stats.duration')}
		value={heartbeat.last_duration_ms != null ? duration(heartbeat.last_duration_ms) : '—'}
		note={heartbeat.last_duration_ms == null ? t('heartbeats.stats.duration_none') : undefined}
	/>
</div>
