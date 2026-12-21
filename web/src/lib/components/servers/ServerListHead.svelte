<script lang="ts">
	// Column titles of the server list; the CPU trend column names its window.
	import { t } from '#lib/i18n/index.svelte.js';
	import { rowGrid, rowGridSelect } from './ServerRow.svelte';
	import { SPARK_WINDOWS, type SparkWindow } from './metrics.js';

	type Props = { minutes: SparkWindow; selecting?: boolean };
	let { minutes, selecting = false }: Props = $props();
	const w = $derived(SPARK_WINDOWS[minutes]);
</script>

<div
	class="grid {selecting
		? rowGridSelect
		: rowGrid} border-l-2 border-l-transparent px-4 py-2.5 text-[0.8125rem] whitespace-nowrap text-text-tertiary"
>
	{#if selecting}<span></span>{/if}<span></span><span>{t('servers.col.server')}</span><span>
		{t('servers.col.cpu')}
	</span>
	<span>{t('servers.col.memory')}</span><span>{t('servers.col.disk')}</span>
	<span class="text-right">{t('servers.col.load')}</span>
	<span>{t('servers.col.cpu_for', { w: t(`servers.range.${w}`) })}</span>
	<span class="text-right">{t('servers.col.up')}</span>
	<span class="text-right">{t('servers.col.agent')}</span>
</div>
