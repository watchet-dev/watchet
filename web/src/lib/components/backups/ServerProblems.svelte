<script lang="ts">
	// What is wrong with the workspace's SFTP server (S19-UI-1): its last failed request, which the hub sends only to
	// members who manage backups, and a disk that is almost full.
	import type { Target } from '#lib/api/types/backups.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatBytes } from '#lib/utils/bytes.js';
	import { formatDateTime } from '#lib/utils/time.js';
	import { lowSpace, serverErrorKey } from './serverForm.js';

	type Props = { target: Target; canWrite: boolean; onReview: () => void };
	let { target, canWrite, onReview }: Props = $props();
</script>

{#if target.error}
	<Callout tone="warning" class="-mt-2 mb-6">
		{#snippet action()}
			{#if canWrite && target.error === 'host_key'}
				<Button variant="outline" size="sm" onclick={onReview}>
					{t('backups.server.review_key')}
				</Button>
			{/if}
		{/snippet}
		{t(serverErrorKey(target.error), {
			time: target.error_ms != null ? formatDateTime(target.error_ms) : '—'
		})}
	</Callout>
{/if}
{#if lowSpace(target)}
	<Callout tone="warning" class="-mt-2 mb-6">
		{t('backups.server.low', {
			free: formatBytes(target.free_bytes),
			total: formatBytes(target.total_bytes)
		})}
	</Callout>
{/if}
