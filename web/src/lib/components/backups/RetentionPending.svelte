<script lang="ts">
	import Callout from '#lib/components/common/Callout.svelte';
	// A lowered retention waits 7 days and any developer can cancel it (§3a).
	import type { Job } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { cancelPending } from './data.js';
	import { countdown } from './format.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import { formatDateTime } from '#lib/utils/time.js';
	import { Button } from '#lib/components/ui/button/index.js';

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
			error = errorMessage(e, 'backups');
		} finally {
			busy = false;
		}
	}
</script>

{#if p}
	<Callout tone="warning" class="mt-4">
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
			<p class="mt-0.5 text-text-secondary">{t('backups.pending.at', { time: formatDateTime(at) })}</p>
			{#if error}<p class="mt-1 text-danger" role="alert">{error}</p>{/if}
		{#snippet action()}
			{#if canWrite}
				<Button variant="outline" size="sm" loading={busy} onclick={handleCancel}>
					{t('backups.pending.cancel')}
				</Button>
			{/if}
		{/snippet}
	</Callout>
{/if}
