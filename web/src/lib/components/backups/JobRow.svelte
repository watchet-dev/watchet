<script lang="ts">
	import Play from '@lucide/svelte/icons/play';
	import Pencil from '@lucide/svelte/icons/pencil';
	import LoaderCircle from '@lucide/svelte/icons/loader-circle';
	import { ws } from '#lib/api/http.js';
	import type { Job, Run } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { useJobActions } from './jobActions.svelte.js';
	import { duration, jobName, jobTone, scheduleLabel, when } from './format.js';
	import { formatBytes } from '#lib/utils/bytes.js';
	import StatusDot from '#lib/components/common/StatusDot.svelte';
	import RunStrip from './RunStrip.svelte';
	import SourceMeta from './SourceMeta.svelte';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Table from '#lib/components/ui/table/index.js';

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

<Table.Row class="group">
	<Table.Cell class="relative w-10">
		{#if tone === 'danger'}<span class="absolute inset-y-0 left-0 w-0.5 bg-danger"></span>{/if}
		<StatusDot {tone} pulse={job.enabled} />
	</Table.Cell>
	<Table.Cell>
		<a href={ws(slug, `/backups/${job.id}`)} class="font-medium text-text-primary hover:underline">
			{jobName(job)}
		</a>
		<SourceMeta source={job.source} labelled={job.label != null} />
	</Table.Cell>
	<Table.Cell><RunStrip {runs} /></Table.Cell>
	<Table.Cell class="whitespace-nowrap tabular-nums">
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
	</Table.Cell>
	<Table.Cell class="text-right tabular-nums">{formatBytes(job.last_size_bytes)}</Table.Cell>
	<Table.Cell class="text-right tabular-nums">{job.snapshot_count}</Table.Cell>
	<Table.Cell class="whitespace-nowrap">
		<div class="tabular-nums">
			{job.enabled ? when(job.next_run_ms) : t('backups.disabled')}
		</div>
		<div class="text-xs text-text-tertiary">{scheduleLabel(job.schedule)}</div>
	</Table.Cell>
	<Table.Cell>
		<Switch
			checked={job.enabled}
			disabled={!canWrite || actions.busy || (!job.enabled && !job.source.present)}
			aria-label={job.enabled ? t('backups.disable') : t('backups.enable')}
			onCheckedChange={(v: boolean) => actions.setEnabled(job, v)}
		/>
	</Table.Cell>
	<Table.Cell class="text-right whitespace-nowrap">
		{#if canWrite}
			<Button
				variant="ghost"
				size="icon-sm"
				title={t('backups.run_now')}
				aria-label={t('backups.run_now')}
				disabled={actions.running || !!job.active_run_id || !job.source.present}
				onclick={() => actions.run(job)}
			>
				{#if actions.running}<LoaderCircle class="size-4 animate-spin" />{:else}<Play
						class="size-4"
					/>{/if}
			</Button>
			<Button
				variant="ghost"
				size="icon-sm"
				title={t('common.edit')}
				aria-label={t('common.edit')}
				onclick={() => onEdit(job)}
			>
				<Pencil class="size-4" />
			</Button>
		{/if}
	</Table.Cell>
</Table.Row>
