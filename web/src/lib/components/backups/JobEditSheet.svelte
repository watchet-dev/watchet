<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/http.js';
	import type { Job } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { nextRuns } from './cron.js';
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
	import { errorText, fullTime } from './format.js';
	import Modal from './Modal.svelte';
	import { btn, help, input, label } from './ui.js';

	type Props = { slug: string; job: Job; onClose: () => void; onSaved: () => void };
	let { slug, job, onClose, onSaved }: Props = $props();

	let open = $state(true);
	// The sheet is mounted per edit with a snapshot of the job, so the form starts from it once.
	let form = $state<Form>(untrack(() => formOf(job)));
	let saving = $state(false);
	let error = $state('');
	let serverErrors = $state<Record<string, string>>({});
	let touched = $state(false);

	$effect(() => {
		if (!open) onClose();
	});

	const errors = $derived(validate(form));
	const preview = $derived(nextRuns(form.schedule, job.time_zone, Date.now()));
	const lowered = $derived(!!patchOf(job, form).retention && lowers(job.retention, form.retention));
	const fieldError = (k: 'schedule' | 'retention' | 'timeout_s') =>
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
			error = errorText(err);
		} finally {
			saving = false;
		}
	}
</script>

<Modal bind:open sheet title={t('backups.edit.title', { name: job.source.name })}>
	<form id="job-edit" class="space-y-6" onsubmit={handleSave} novalidate>
		<section>
			<span class={label}>{t('backups.edit.schedule')}</span>
			<div class="mb-2 flex flex-wrap gap-1.5">
				{#each PRESETS as p (p.id)}
					<button
						type="button"
						class="{btn.secondary} {btn.sm} {form.schedule.trim() === p.cron
							? 'border-brand-blue'
							: ''}"
						onclick={() => (form.schedule = p.cron)}
					>
						{t(`backups.preset.${p.id}`)}
					</button>
				{/each}
			</div>
			<input
				class="{input} font-mono"
				bind:value={form.schedule}
				aria-label={t('backups.edit.cron')}
				aria-invalid={!!fieldError('schedule')}
				spellcheck="false"
			/>
			{#if fieldError('schedule')}<p class="mt-1.5 text-xs text-danger">
					{fieldError('schedule')}
				</p>{/if}
			<p class={help}>{t('backups.edit.cron_help', { tz: job.time_zone })}</p>
			{#if preview.length}
				<p class="mt-2 text-xs text-text-secondary">{t('backups.edit.next_runs')}</p>
				<ul class="mt-1 space-y-0.5 text-[13px] text-text-primary tabular-nums">
					{#each preview as ms (ms)}<li>{fullTime(ms)}</li>{/each}
				</ul>
			{/if}
		</section>

		<section>
			<span class={label}>{t('backups.edit.retention')}</span>
			<div class="grid grid-cols-4 gap-3">
				{#each RETENTION_KEYS as k (k)}
					<label class="block">
						<span class="mb-1 block text-xs text-text-tertiary">{t(`backups.keep.${k}`)}</span>
						<input
							type="number"
							min="0"
							max="1000"
							class="{input} tabular-nums"
							bind:value={form.retention[k]}
							aria-invalid={!!fieldError('retention')}
						/>
					</label>
				{/each}
			</div>
			{#if fieldError('retention')}<p class="mt-1.5 text-xs text-danger">
					{fieldError('retention')}
				</p>{/if}
			<p class={help}>{t('backups.edit.retention_help')}</p>
			{#if lowered}
				<p
					class="mt-2 rounded-lg border border-warning-edge bg-warning-tint px-3 py-2 text-[13px] text-text-primary"
				>
					{t('backups.edit.lowered')}
				</p>
			{/if}
		</section>

		<section>
			<label class="block max-w-[200px]">
				<span class={label}>{t('backups.edit.timeout')}</span>
				<input
					type="number"
					min="1"
					max="360"
					class="{input} tabular-nums"
					bind:value={form.timeoutMin}
				/>
			</label>
			{#if fieldError('timeout_s')}<p class="mt-1.5 text-xs text-danger">
					{fieldError('timeout_s')}
				</p>{/if}
		</section>

		{#if error}<p class="text-sm text-danger" role="alert">{error}</p>{/if}
	</form>
	{#snippet footer()}
		<button type="button" class={btn.ghost} onclick={() => (open = false)}>
			{t('common.cancel')}
		</button>
		<button type="submit" form="job-edit" class={btn.primary} disabled={saving}>
			{t('common.save')}
		</button>
	{/snippet}
</Modal>
