<script lang="ts">
	import type { Snapshot } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import { Paged } from './paged.svelte.js';
	import RestoreDialog from './RestoreDialog.svelte';
	import SnapshotTable from './SnapshotTable.svelte';
	import { Button } from '#lib/components/ui/button/index.js';

	type Props = {
		slug: string;
		path: string;
		canRestore: boolean;
		showSource?: boolean;
		/** A snapshot id to mark, from a run's snapshot link. */
		marked?: string | null;
	};
	let { slug, path, canRestore, showSource = false, marked = null }: Props = $props();

	const list = new Paged<Snapshot>(() => path);
	let restoring = $state<Snapshot | null>(null);

	$effect(() => {
		void list.reload();
		return list.stop;
	});
</script>

{#if list.error}
	<div class="p-4"><ErrorState scope="backups" error={list.error} onretry={list.reload} /></div>
{:else if list.loading && !list.items.length}
	<p class="px-5 py-8 text-center text-sm text-text-tertiary">{t('common.loading')}</p>
{:else}
	<SnapshotTable
		{slug}
		snapshots={list.items}
		{canRestore}
		{showSource}
		{marked}
		onRestore={(s: Snapshot) => (restoring = s)}
	/>
	{#if list.more}
		<div class="border-t border-border-subtle px-5 py-2.5">
			<Button variant="ghost" size="sm" disabled={list.loading} onclick={list.loadMore}>
				{t('backups.show_more')}
			</Button>
		</div>
	{/if}
{/if}

{#if restoring}
	<RestoreDialog {slug} snapshot={restoring} onClose={() => (restoring = null)} />
{/if}
