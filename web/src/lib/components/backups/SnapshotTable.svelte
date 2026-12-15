<script lang="ts">
	import type { Snapshot } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatBytes } from '#lib/utils/bytes.js';
	import { formatDateTime } from '#lib/utils/time.js';
	import { jobHref } from './links.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import * as Table from '#lib/components/ui/table/index.js';

	type Props = {
		slug: string;
		snapshots: Snapshot[];
		canRestore: boolean;
		showSource?: boolean;
		marked?: string | null;
		onRestore: (s: Snapshot) => void;
	};
	let {
		slug,
		snapshots,
		canRestore,
		showSource = false,
		marked = null,
		onRestore
	}: Props = $props();
</script>

{#if !snapshots.length}
	<p class="px-5 py-8 text-center text-sm text-text-tertiary">{t('backups.snap.empty')}</p>
{:else}
	<Table.Root>
		<Table.Header>
			<Table.Row>
				<Table.Head>{t('backups.snap.time')}</Table.Head>
				{#if showSource}<Table.Head>{t('backups.col.database')}</Table.Head>{/if}
				<Table.Head class="text-right">{t('backups.col.size')}</Table.Head>
				<Table.Head>{t('backups.snap.id')}</Table.Head>
				<Table.Head></Table.Head>
			</Table.Row>
		</Table.Header>
		<Table.Body>
			{#each snapshots as s (s.snapshot_id)}
				<Table.Row data-state={marked === s.snapshot_id ? 'selected' : undefined}>
					<Table.Cell class="tabular-nums">
						{formatDateTime(s.time_ms)}
						<div class="text-xs text-text-tertiary">
							{t('backups.snap.received', { time: formatDateTime(s.received_ms) })}
						</div>
					</Table.Cell>
					{#if showSource}<Table.Cell>
							{#if s.job_id}
								<a href={jobHref(slug, s.job_id)} class="text-text-primary hover:underline">
									{s.source_name}
								</a>
							{:else}{s.source_name}{/if}
						</Table.Cell>{/if}
					<Table.Cell class="text-right tabular-nums">{formatBytes(s.size_bytes)}</Table.Cell>
					<Table.Cell class="font-mono text-text-secondary">
						{s.short_id}
						{#if !s.present}
							<Badge variant="warning" class="ml-2 font-sans">
								{t('backups.snap.missing')}
							</Badge>
						{/if}
					</Table.Cell>
					<Table.Cell class="text-right">
						{#if canRestore}
							<!-- A missing snapshot restores through a point-in-time token only (RestoreDialog). -->
							<Button variant="outline" size="sm" onclick={() => onRestore(s)}>
								{t('backups.restore.button')}
							</Button>
						{/if}
					</Table.Cell>
				</Table.Row>
			{/each}
		</Table.Body>
	</Table.Root>
{/if}
