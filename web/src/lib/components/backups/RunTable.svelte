<script lang="ts">
	import type { Run } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { duration, statusTone } from './format.js';
	import { tones } from '#lib/components/common/styles.js';
	import { formatBytes } from '#lib/utils/bytes.js';
	import { formatDateTime } from '#lib/utils/time.js';
	import StatusDot from '#lib/components/common/StatusDot.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import type { Paged } from './paged.svelte.js';
	import RunLogSheet from './RunLogSheet.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Table from '#lib/components/ui/table/index.js';

	type Props = { slug: string; list: Paged<Run> };
	let { slug, list }: Props = $props();

	let open = $state<Run | null>(null);
</script>

{#if list.error && !list.items.length}
	<div class="p-4"><ErrorState scope="backups" error={list.error} onretry={list.reload} /></div>
{:else if list.loading && !list.items.length}
	<p class="px-5 py-8 text-center text-sm text-text-tertiary">{t('common.loading')}</p>
{:else if !list.items.length}
	<p class="px-5 py-8 text-center text-sm text-text-tertiary">{t('backups.runs.empty')}</p>
{:else}
	<Table.Root>
		<Table.Header>
			<Table.Row>
				<Table.Head>{t('backups.status')}</Table.Head>
				<Table.Head>{t('backups.runs.trigger')}</Table.Head>
				<Table.Head>{t('backups.runs.start')}</Table.Head>
				<Table.Head class="text-right">{t('backups.runs.duration')}</Table.Head>
				<Table.Head class="text-right">{t('backups.runs.size')}</Table.Head>
				<Table.Head>{t('backups.runs.error')}</Table.Head>
			</Table.Row>
		</Table.Header>
		<Table.Body>
			{#each list.items as r (r.id)}
				<Table.Row>
					<Table.Cell>
						<span class="inline-flex items-center gap-2 {tones[statusTone(r.status)].text}">
							<StatusDot tone={statusTone(r.status)} />{t(`backups.run.${r.status}`)}
						</span>
					</Table.Cell>
					<Table.Cell class="text-text-secondary">{t(`backups.trigger.${r.trigger}`)}</Table.Cell>
					<Table.Cell class="tabular-nums">
						{formatDateTime(r.started_ms ?? r.created_ms)}
					</Table.Cell>
					<Table.Cell class="text-right tabular-nums">{duration(r.duration_ms)}</Table.Cell>
					<Table.Cell class="text-right tabular-nums">{formatBytes(r.dump_bytes)}</Table.Cell>
					<Table.Cell>
						<div class="flex max-w-[26.25rem] items-center gap-3">
							<span class="truncate text-danger" title={r.error}>{r.error}</span>
							<Button
								variant="link"
								onclick={() => (open = r)}
								class="ml-auto shrink-0 text-[0.8125rem]"
							>
								{t('backups.log.open')}
							</Button>
						</div>
					</Table.Cell>
				</Table.Row>
			{/each}
		</Table.Body>
	</Table.Root>
	{#if list.more}
		<div class="border-t border-border-subtle px-5 py-2.5">
			<Button variant="ghost" size="sm" disabled={list.loading} onclick={list.loadMore}>
				{t('backups.show_more')}
			</Button>
		</div>
	{/if}
{/if}

{#if open}<RunLogSheet {slug} run={open} onClose={() => (open = null)} />{/if}
