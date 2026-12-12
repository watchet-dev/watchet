<script lang="ts">
	import Callout from '#lib/components/common/Callout.svelte';
	import type { Run } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { duration, statusTone } from './format.js';
	import { tones } from '#lib/components/common/styles.js';
	import { formatBytes } from '#lib/utils/bytes.js';
	import { formatDateTime } from '#lib/utils/time.js';
	import Sheet from '#lib/components/common/Sheet.svelte';

	type Props = { run: Run; onClose: () => void };
	let { run, onClose }: Props = $props();

	let open = $state(true);
	$effect(() => {
		if (!open) onClose();
	});
	const started = $derived(run.started_ms ?? run.created_ms);
</script>

<Sheet bind:open title={t('backups.log.title', { time: formatDateTime(started) })}>
	<dl class="mb-4 grid grid-cols-2 gap-3 text-sm">
		<div>
			<dt class="text-xs text-text-tertiary">{t('backups.status')}</dt>
			<dd class={tones[statusTone(run.status)].text}>{t(`backups.run.${run.status}`)}</dd>
		</div>
		<div>
			<dt class="text-xs text-text-tertiary">{t('backups.runs.trigger')}</dt>
			<dd>{t(`backups.trigger.${run.trigger}`)}</dd>
		</div>
		<div>
			<dt class="text-xs text-text-tertiary">{t('backups.runs.duration')}</dt>
			<dd class="tabular-nums">{duration(run.duration_ms)}</dd>
		</div>
		<div>
			<dt class="text-xs text-text-tertiary">{t('backups.runs.size')}</dt>
			<dd class="tabular-nums">
				{formatBytes(run.dump_bytes)}
				{#if run.added_bytes != null}
					<span class="text-text-tertiary">
						{t('backups.runs.added', { size: formatBytes(run.added_bytes) })}
					</span>
				{/if}
			</dd>
		</div>
	</dl>
	{#if run.error}
		<Callout tone="danger" class="mb-4">
			{run.error}
		</Callout>
	{/if}
	<h3 class="mb-2 text-[0.8125rem] text-text-secondary">{t('backups.log.tail')}</h3>
	{#if run.log_tail}
		<pre
			class="max-h-[60vh] overflow-auto rounded-lg border border-border-subtle bg-canvas p-3 font-mono text-xs leading-5 text-text-secondary">{run.log_tail}</pre>
	{:else}
		<p class="text-sm text-text-tertiary">{t('backups.log.empty')}</p>
	{/if}
</Sheet>
