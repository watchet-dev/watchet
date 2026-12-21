<script lang="ts">
	import NumberInput from '#lib/components/common/NumberInput.svelte';
	import Callout from '#lib/components/common/Callout.svelte';
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/http.js';
	import type { Job } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { nextRuns } from './cron.js';
	import { jobName } from './format.js';
	import TimeoutField from './TimeoutField.svelte';
	import { patchJob } from './data.js';
	import {
		PRESETS,
		RETENTION_KEYS,
		formOf,
		lowers,
		patchOf,
		validate,
		type Form
	} from './editJob.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import { changed } from '#lib/components/common/unsaved.js';
	import { formatDateTime } from '#lib/utils/time.js';
	import Sheet from '#lib/components/common/Sheet.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import Field from '#lib/components/common/Field.svelte';
	import SwitchField from '#lib/components/common/SwitchField.svelte';

	type Props = { slug: string; job: Job; onClose: () => void; onSaved: () => void };
	let { slug, job, onClose, onSaved }: Props = $props();

	let open = $state(true);
	// The sheet is mounted per edit with a snapshot of the job, so the form starts from it once.
	const initial = untrack(() => formOf(job));
	let form = $state<Form>(untrack(() => formOf(job)));
	let saving = $state(false);
	let error = $state('');
	let serverErrors = $state<Record<string, string>>({});
	let touched = $state(false);

	$effect(() => {
		if (!open) onClose();
	});

	const errors = $derived(validate(form));
	const dirty = $derived(changed(initial, form));
	const preview = $derived(nextRuns(form.schedule, job.time_zone, Date.now()));
	const lowered = $derived(!!patchOf(job, form).retention && lowers(job.retention, form.retention));
	const fieldError = (k: 'label' | 'schedule' | 'retention' | 'timeout_s') =>
		serverErrors[k] ?? (touched && errors[k] ? t(`backups.edit.err.${errors[k]}`) : '');

	async function handleSave(e: SubmitEvent) {
		e.preventDefault();
		touched = true;
		if (Object.keys(errors).length) return;
		const body = patchOf(job, form);
		if (!Object.keys(body).length) return (open = false);
		saving = true;
		error = '';
		serverErrors = {};
		try {
			await patchJob(slug, job.id, body);
			onSaved();
			open = false;
		} catch (err) {
			if (err instanceof ApiError && err.code === 'validation')
				for (const [k, v] of Object.entries(err.fields)) serverErrors[k] = v.message;
			error = errorMessage(err, 'backups');
		} finally {
			saving = false;
		}
	}
</script>

<Sheet bind:open {dirty} title={t('backups.edit.title', { name: jobName(job) })}>
	<form id="job-edit" class="space-y-6" onsubmit={handleSave} novalidate>
		<Field
			id="job-label"
			label={t('backups.edit.label')}
			error={fieldError('label')}
			help={t('backups.edit.label_help', { name: job.source.name })}
		>
			<Input
				id="job-label"
				bind:value={form.label}
				maxlength={80}
				placeholder={job.source.name}
				aria-invalid={!!fieldError('label')}
			/>
		</Field>
		<Field
			id="job-schedule"
			label={t('backups.edit.schedule')}
			error={fieldError('schedule')}
			help={t('backups.edit.cron_help')}
		>
			<div class="flex flex-wrap gap-1.5">
				{#each PRESETS as p (p.id)}
					<Button
						variant="outline"
						size="sm"
						onclick={() => (form.schedule = p.cron)}
						class={form.schedule.trim() === p.cron ? 'border-brand-blue' : ''}
					>
						{t(`backups.preset.${p.id}`)}
					</Button>
				{/each}
			</div>
			<Input
				id="job-schedule"
				class="font-mono"
				bind:value={form.schedule}
				aria-invalid={!!fieldError('schedule')}
				spellcheck="false"
			/>
			{#if preview.length}
				<p class="text-xs text-text-secondary">{t('backups.edit.next_runs')}</p>
				<ul class="space-y-0.5 text-[0.8125rem] text-text-primary tabular-nums">
					{#each preview as ms (ms)}<li>{formatDateTime(ms)}</li>{/each}
				</ul>
			{/if}
		</Field>

		<Field
			label={t('backups.edit.retention')}
			error={fieldError('retention')}
			help={t('backups.edit.retention_help')}
		>
			<div class="grid grid-cols-4 gap-3">
				{#each RETENTION_KEYS as k (k)}
					<Field id="job-keep-{k}" label={t(`backups.keep.${k}`)}>
						<NumberInput
							id="job-keep-{k}"
							min="0"
							max="1000"
							class="tabular-nums"
							bind:value={form.retention[k]}
							aria-invalid={!!fieldError('retention')}
						/>
					</Field>
				{/each}
			</div>
			{#if lowered}<Callout tone="warning">{t('backups.edit.lowered')}</Callout>{/if}
		</Field>

		<TimeoutField bind:value={form.timeoutS} error={fieldError('timeout_s')} />

		<SwitchField
			bind:checked={form.shrinkAlert}
			label={t('backups.edit.shrink')}
			hint={t('backups.edit.shrink_help')}
		/>

		{#if error}<Callout tone="danger">{error}</Callout>{/if}
	</form>
	{#snippet footer(close)}
		<Button variant="ghost" onclick={close}>
			{t('common.cancel')}
		</Button>
		<Button type="submit" form="job-edit" disabled={saving}>
			{t('common.save')}
		</Button>
	{/snippet}
</Sheet>
