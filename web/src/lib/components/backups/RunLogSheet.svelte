<script lang="ts">
	import Callout from '#lib/components/common/Callout.svelte';
	import type { Run } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { duration, statusTone } from './format.js';
	import { snapshotHref } from './links.js';
	import { tones } from '#lib/components/common/styles.js';
	import { formatBytes } from '#lib/utils/bytes.js';
	import { formatDateTime } from '#lib/utils/time.js';
	import Sheet from '#lib/components/common/Sheet.svelte';

	type Props = { slug: string; run: Run; onClose: () => void };
	let { slug, run, onClose }: Props = $props();

	let open = $state(true);
	$effect(() => {
		if (!open) onClose();
	});
	const started = $derived(run.started_ms ?? run.created_ms);
	const at = (ms: number | null) => (ms == null ? '—' : formatDateTime(ms));
</script>

{#snippet fact(name: string, value: string, tone = '')}
	<div>
		<dt class="text-xs text-text-tertiary">{name}</dt>
		<dd class="tabular-nums {tone}">{value}</dd>
	</div>
{/snippet}

<Sheet bind:open title={t('backups.log.title', { time: formatDateTime(started) })}>
	<dl class="mb-4 grid grid-cols-2 gap-3 text-sm">
		{@render fact(
			t('backups.status'),
			t(`backups.run.${run.status}`),
			tones[statusTone(run.status)].text
		)}
		{@render fact(t('backups.runs.trigger'), t(`backups.trigger.${run.trigger}`))}
		{#if run.slot_ms != null}{@render fact(t('backups.runs.slot'), at(run.slot_ms))}{/if}
		{@render fact(t('backups.runs.finished'), at(run.finished_ms))}
		{@render fact(t('backups.runs.duration'), duration(run.duration_ms))}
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
		<div>
			<dt class="text-xs text-text-tertiary">{t('backups.runs.snapshot')}</dt>
			<dd class="font-mono">
				{#if run.snapshot_id}
					<!-- restic's short id is the first 8 hex digits of the snapshot id. -->
					<a href={snapshotHref(slug, run.job_id, run.snapshot_id)} class="hover:underline">
						{run.snapshot_id.slice(0, 8)}
					</a>
				{:else}—{/if}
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
