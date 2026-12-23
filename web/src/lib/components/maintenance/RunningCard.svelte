<script lang="ts">
	// Maintenance that runs now: what it covers, until when, and "End now".
	import type { MaintenanceRun } from '#lib/api/types/maintenance.js';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatStamp } from '#lib/utils/time.js';
	import { coversText, untilText } from './format.js';

	type Props = { runs: MaintenanceRun[]; canWrite: boolean; onend: (r: MaintenanceRun) => void };
	let { runs, canWrite, onend }: Props = $props();
</script>

<Card.Root class="gap-0 pb-0">
	<Card.Header class="pb-4"><Card.Title>{t('maintenance.running')}</Card.Title></Card.Header>
	{#each runs as r (r.id)}
		<div
			class="flex flex-wrap items-center gap-x-4 gap-y-2 border-t border-border-subtle px-5 py-3"
		>
			<div class="min-w-48 flex-1">
				<p class="truncate font-semibold" title={r.name}>{r.name}</p>
				<p class="text-xs text-text-tertiary">{coversText(r.all, r.items)}</p>
			</div>
			<span title={formatStamp(r.end_ms)}>
				<StatusBadge tone="info">
					{t('maintenance.until', { time: untilText(r.end_ms) })}
				</StatusBadge>
			</span>
			{#if canWrite}
				<Button variant="outline" size="sm" onclick={() => onend(r)}>{t('maintenance.end')}</Button>
			{/if}
		</div>
	{/each}
</Card.Root>
