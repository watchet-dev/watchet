<script lang="ts">
	// Bulk actions over the selected issues (route 127): resolve, ignore, unresolve, and delete after a
	// question.
	import type { BulkAction } from '#lib/api/types/errors.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import ConfirmDialog from '#lib/components/common/ConfirmDialog.svelte';
	import { Button } from '#lib/components/ui/button/index.js';

	type Props = {
		count: number;
		busy: boolean;
		error: string;
		onaction: (a: BulkAction) => void;
		/** Rejects when the delete fails; the dialog shows the error. */
		ondelete: () => Promise<void>;
	};
	let { count, busy, error, onaction, ondelete }: Props = $props();
	let deleting = $state(false);
</script>

<div class="flex flex-wrap items-center gap-2 text-sm">
	<span class="text-text-secondary">{tn('errors.bulk.selected', count)}</span>
	<Button variant="success" size="sm" disabled={busy} onclick={() => onaction('resolve')}>
		{t('errors.action.resolve')}
	</Button>
	<Button variant="outline" size="sm" disabled={busy} onclick={() => onaction('ignore')}>
		{t('errors.action.ignore')}
	</Button>
	<Button variant="ghost" size="sm" disabled={busy} onclick={() => onaction('unresolve')}>
		{t('errors.action.unresolve')}
	</Button>
	<Button variant="destructive" size="sm" disabled={busy} onclick={() => (deleting = true)}>
		{t('errors.bulk.delete')}
	</Button>
	{#if error}<span class="text-danger">{error}</span>{/if}
</div>

<ConfirmDialog
	scope="errors"
	bind:open={deleting}
	title={tn('errors.bulk.delete.title', count)}
	description={t('errors.bulk.delete.text')}
	confirmLabel={t('errors.bulk.delete')}
	onconfirm={ondelete}
/>
