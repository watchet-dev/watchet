<script lang="ts">
	// The last N runs, oldest first, one segment each; empty slots in `track` (DESIGN.md uptime bar).
	import type { Run } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { bytes, duration, fullTime, statusTone, toneBg } from './format.js';

	type Props = { runs: Run[]; size?: number };
	let { runs, size = 14 }: Props = $props();

	const shown = $derived(runs.slice(0, size).reverse());
	const pad = $derived(Math.max(0, size - shown.length));

	const tip = (r: Run) =>
		[
			fullTime(r.started_ms ?? r.created_ms),
			t(`backups.run.${r.status}`),
			r.duration_ms != null ? duration(r.duration_ms) : '',
			r.dump_bytes != null ? bytes(r.dump_bytes) : '',
			r.error
		]
			.filter(Boolean)
			.join(' · ');
</script>

<div class="flex h-7 gap-0.5" aria-label={t('backups.col.runs', { n: size })}>
	{#each { length: pad }, i (i)}
		<span class="w-2.5 rounded-xs bg-track"></span>
	{/each}
	{#each shown as r (r.id)}
		<span
			class="w-2.5 rounded-xs hover:brightness-125 {toneBg[statusTone(r.status)]}"
			title={tip(r)}
		></span>
	{/each}
</div>
