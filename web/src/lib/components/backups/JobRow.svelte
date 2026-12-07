<script lang="ts">
	import Play from '@lucide/svelte/icons/play';
	import Pencil from '@lucide/svelte/icons/pencil';
	import LoaderCircle from '@lucide/svelte/icons/loader-circle';
	import { ws } from '#lib/api/http.js';
	import type { Job, Run } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { useJobActions } from './jobActions.svelte.js';
	import { bytes, duration, jobTone, scheduleText, when } from './format.js';
	import Dot from './Dot.svelte';
	import RunStrip from './RunStrip.svelte';
	import SourceMeta from './SourceMeta.svelte';
	import Toggle from './Toggle.svelte';
	import { btn } from './ui.js';

	type Props = {
		slug: string;
		job: Job;
		runs: Run[];
		canWrite: boolean;
		onEdit: (job: Job) => void;
		onChanged: () => void;
		onNotice: (text: string, ok: boolean) => void;
	};
	let { slug, job, runs, canWrite, onEdit, onChanged, onNotice }: Props = $props();

	const actions = useJobActions(
		() => slug,
		() => onChanged(),
		(text, ok) => onNotice(text, ok)
	);
	const tone = $derived(jobTone(job));
	const last = $derived(runs[0]);
	const failed = $derived(job.last_status === 'failed' || job.last_status === 'outcome_unknown');
</script>

<tr class="group border-t border-border-subtle hover:bg-fill-hover">
	<td class="relative w-10 pl-5">
		{#if tone === 'danger'}<span class="absolute inset-y-0 left-0 w-0.5 bg-danger"></span>{/if}
		<Dot {tone} pulse={job.enabled} />
	</td>
	<td class="py-2.5 pr-4">
		<a href={ws(slug, `/backups/${job.id}`)} class="font-medium text-text-primary hover:underline">
			{job.source.name}
		</a>
		<SourceMeta source={job.source} />
	</td>
	<td class="pr-4"><RunStrip {runs} /></td>
	<td class="pr-4 text-sm whitespace-nowrap tabular-nums">
		{#if job.active_run_id}
			<span class="text-info">{t('backups.running')}</span>
		{:else if job.missed_since_ms != null}
			<span class="text-danger">
				{t('backups.missed_since', { time: when(job.missed_since_ms) })}
			</span>
		{:else if failed}
			<span class="text-danger">{t('backups.failed_at', { time: when(job.last_run_ms) })}</span>
		{:else if job.last_run_ms != null}
			{when(job.last_run_ms)}{#if last?.duration_ms != null}<span class="text-text-tertiary">
					· {duration(last.duration_ms)}
				</span>{/if}
		{:else}
			<span class="text-text-tertiary">{t('backups.never')}</span>
		{/if}
	</td>
	<td class="pr-4 text-right text-sm tabular-nums">{bytes(job.last_size_bytes)}</td>
	<td class="pr-4 text-right text-sm tabular-nums">{job.snapshot_count}</td>
	<td class="pr-4 text-sm whitespace-nowrap">
		<div class="tabular-nums">
			{job.enabled ? when(job.next_run_ms) : t('backups.disabled')}
		</div>
		<div class="text-xs text-text-tertiary">{scheduleText(job.schedule)}</div>
	</td>
	<td class="pr-2">
		<Toggle
			checked={job.enabled}
			disabled={!canWrite || actions.busy || (!job.enabled && !job.source.present)}
			label={job.enabled ? t('backups.disable') : t('backups.enable')}
			onChange={(v: boolean) => actions.setEnabled(job, v)}
		/>
	</td>
	<td class="pr-5 text-right whitespace-nowrap">
		{#if canWrite}
			<button
				type="button"
				class="{btn.ghost} {btn.icon}"
				title={t('backups.run_now')}
				aria-label={t('backups.run_now')}
				disabled={actions.running || !!job.active_run_id || !job.source.present}
				onclick={() => actions.run(job)}
			>
				{#if actions.running}<LoaderCircle class="size-4 animate-spin" />{:else}<Play
						class="size-4"
					/>{/if}
			</button>
			<button
				type="button"
				class="{btn.ghost} {btn.icon}"
				title={t('common.edit')}
				aria-label={t('common.edit')}
				onclick={() => onEdit(job)}
			>
				<Pencil class="size-4" />
			</button>
		{/if}
	</td>
</tr>
