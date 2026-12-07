<script lang="ts">
	import type { Latest, Server, ServerAlertKind } from '#lib/api/types/servers.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import StatTile from './StatTile.svelte';
	import { bytes, num } from './format.js';
	import { fullestDisk, limit, over, type Effective } from './metrics.js';

	type Props = { latest: Latest; server: Server; eff: Record<ServerAlertKind, Effective> | null };
	let { latest, server, eff }: Props = $props();
	const s = $derived(latest.sample);
	const disk = $derived(fullestDisk(latest.disks));
	const cores = $derived(server.host_info?.cores ?? 0);
	const loadLim = $derived(limit(eff, 'load'));
	const tone = (bad: boolean): 'warning' | 'default' => (bad ? 'warning' : 'default');
	const [gib, unit] = $derived(s ? bytes(s.mem.used).split(' ') : ['—', '']);
</script>

<div class="grid grid-cols-4 gap-4">
	<StatTile
		label={t('servers.metric.cpu')}
		value={num(s?.cpu)}
		unit={s ? '%' : ''}
		tone={tone(over(s?.cpu, limit(eff, 'cpu')))}
	>
		{#snippet sub()}{cores ? tn('servers.stat.cores', cores) : '—'}{/snippet}
	</StatTile>
	<StatTile
		label={t('servers.metric.memory')}
		value={gib}
		unit={s ? `${unit} ${t('servers.stat.of', { v: bytes(s.mem.total) })}` : ''}
		tone={tone(over(s?.mem.pct, limit(eff, 'mem')))}
	>
		{#snippet sub()}{s ? t('servers.stat.used_pct', { v: num(s.mem.pct) }) : '—'}{/snippet}
	</StatTile>
	<StatTile
		label={disk ? t('servers.stat.disk_mount', { m: disk.mount }) : t('servers.metric.disk')}
		value={num(disk?.pct)}
		unit={disk ? '%' : ''}
		tone={tone(over(disk?.pct, limit(eff, 'disk')))}
	>
		{#snippet sub()}{disk ? t('servers.disks.free', { v: bytes(disk.avail) }) : '—'}{/snippet}
	</StatTile>
	<StatTile
		label={t('servers.metric.load')}
		value={num(s?.load[0], 2)}
		tone={tone(over(s?.load[0], loadLim != null && cores ? loadLim * cores : null))}
	>
		{#snippet sub()}
			{s ? t('servers.stat.load', { l5: num(s.load[1], 2), l15: num(s.load[2], 2) }) : '—'}
		{/snippet}
	</StatTile>
</div>
