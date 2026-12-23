<script lang="ts">
	import type { Latest, Server, ServerAlertKind } from '#lib/api/types/servers.js';
	import StatCard from '#lib/components/common/StatCard.svelte';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { bytes, num } from './format.js';
	import { fullestDisk, limit, over, type Effective } from './metrics.js';
	import { hottest } from './temperature.js';

	type Props = { latest: Latest; server: Server; eff: Record<ServerAlertKind, Effective> | null };
	let { latest, server, eff }: Props = $props();
	const s = $derived(latest.sample);
	const disk = $derived(fullestDisk(latest.disks));
	const cores = $derived(server.host_info?.cores ?? 0);
	const loadLim = $derived(limit(eff, 'load'));
	const tone = (bad: boolean) => (bad ? ('warning' as const) : undefined);
	const [gib, unit] = $derived(s ? bytes(s.mem.used).split(' ') : ['—', '']);
	const cpuTemp = $derived(hottest(latest.temps, 'cpu'));
	const cpuNote = $derived(
		[cores ? tn('servers.stat.cores', cores) : '', cpuTemp == null ? '' : `${num(cpuTemp)} °C`]
			.filter(Boolean)
			.join(' · ')
	);
	const swap = $derived(s && s.swap.total > 0 ? s.swap : null);
</script>

<div class="grid grid-cols-5 gap-4">
	<StatCard
		label={t('servers.metric.cpu')}
		value={num(s?.cpu)}
		unit={s ? '%' : undefined}
		tone={tone(over(s?.cpu, limit(eff, 'cpu')))}
		note={cpuNote || '—'}
	/>
	<StatCard
		label={t('servers.metric.memory')}
		value={gib}
		unit={s ? `${unit} ${t('servers.stat.of', { v: bytes(s.mem.total) })}` : undefined}
		tone={tone(over(s?.mem.pct, limit(eff, 'mem')))}
		note={s ? t('servers.stat.used_pct', { v: num(s.mem.pct) }) : '—'}
	/>
	<StatCard
		label={t('servers.metric.swap')}
		value={num(swap?.pct)}
		unit={swap ? '%' : undefined}
		tone={tone(over(swap?.pct, limit(eff, 'swap')))}
		note={swap
			? `${bytes(swap.used)} ${t('servers.stat.of', { v: bytes(swap.total) })}`
			: s
				? t('servers.stat.no_swap')
				: '—'}
	/>
	<StatCard
		label={disk ? t('servers.stat.disk_mount', { m: disk.mount }) : t('servers.metric.disk')}
		value={num(disk?.pct)}
		unit={disk ? '%' : undefined}
		tone={tone(over(disk?.pct, limit(eff, 'disk')))}
		note={disk ? t('servers.disks.free', { v: bytes(disk.avail) }) : '—'}
	/>
	<StatCard
		label={t('servers.metric.load')}
		value={num(s?.load[0], 2)}
		tone={tone(over(s?.load[0], loadLim != null && cores ? loadLim * cores : null))}
		note={s ? t('servers.stat.load', { l5: num(s.load[1], 2), l15: num(s.load[2], 2) }) : '—'}
	/>
</div>
