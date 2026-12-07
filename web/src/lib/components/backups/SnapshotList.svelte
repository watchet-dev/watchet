<script lang="ts">
	import type { Snapshot } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import LoadError from './LoadError.svelte';
	import { Paged } from './paged.svelte.js';
	import RestoreDialog from './RestoreDialog.svelte';
	import SnapshotTable from './SnapshotTable.svelte';
	import { btn } from './ui.js';

	type Props = { slug: string; path: string; canRestore: boolean; showSource?: boolean };
	let { slug, path, canRestore, showSource = false }: Props = $props();

	const list = new Paged<Snapshot>(() => path);
	let restoring = $state<Snapshot | null>(null);

	$effect(() => {
		void list.reload();
		return list.stop;
	});
</script>

{#if list.error}
	<div class="p-4"><LoadError error={list.error} onRetry={list.reload} /></div>
{:else if list.loading && !list.items.length}
	<p class="px-5 py-8 text-center text-sm text-text-tertiary">{t('common.loading')}</p>
{:else}
	<SnapshotTable
		snapshots={list.items}
		{canRestore}
		{showSource}
		onRestore={(s: Snapshot) => (restoring = s)}
	/>
	{#if list.more}
		<div class="border-t border-border-subtle px-5 py-2.5">
			<button
				type="button"
				class="{btn.ghost} {btn.sm}"
				disabled={list.loading}
				onclick={list.loadMore}
			>
				{t('backups.show_more')}
			</button>
		</div>
	{/if}
{/if}

{#if restoring}
	<RestoreDialog {slug} snapshot={restoring} onClose={() => (restoring = null)} />
{/if}
