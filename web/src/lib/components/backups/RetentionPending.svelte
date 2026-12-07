<script lang="ts">
	// A lowered retention waits 7 days and any developer can cancel it (§3a).
	import type { Job } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { cancelPending } from './data.js';
	import { countdown, errorText, fullTime } from './format.js';
	import { btn } from './ui.js';

	type Props = { slug: string; job: Job; canWrite: boolean; onChanged: () => void };
	let { slug, job, canWrite, onChanged }: Props = $props();

	let busy = $state(false);
	let error = $state('');
	const p = $derived(job.retention_pending);
	const at = $derived(job.retention_effective_ms ?? 0);

	async function handleCancel() {
		busy = true;
		error = '';
		try {
			await cancelPending(slug, job.id);
			onChanged();
		} catch (e) {
			error = errorText(e);
		} finally {
			busy = false;
		}
	}
</script>

{#if p}
	<div
		class="mt-4 flex items-start gap-4 rounded-lg border border-warning-edge bg-warning-tint px-4 py-3 text-[13px]"
	>
		<div class="flex-1 text-text-primary">
			<p>
				{t('backups.pending.text', {
					value: t('backups.retention_value', {
						last: p.last,
						daily: p.daily,
						weekly: p.weekly,
						monthly: p.monthly
					}),
					in: countdown(at)
				})}
			</p>
			<p class="mt-0.5 text-text-secondary">{t('backups.pending.at', { time: fullTime(at) })}</p>
			{#if error}<p class="mt-1 text-danger" role="alert">{error}</p>{/if}
		</div>
		{#if canWrite}
			<button type="button" class="{btn.secondary} {btn.sm}" disabled={busy} onclick={handleCancel}>
				{t('backups.pending.cancel')}
			</button>
		{/if}
	</div>
{/if}
