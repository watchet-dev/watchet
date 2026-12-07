<script lang="ts">
	// Bulk actions over the selected issues (route 127): resolve, ignore, unresolve.
	import type { BulkAction } from '#lib/api/types/errors.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';

	type Props = {
		count: number;
		busy: boolean;
		error: string;
		onaction: (a: BulkAction) => void;
	};
	let { count, busy, error, onaction }: Props = $props();
</script>

<div class="flex items-center gap-2 text-sm">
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
	{#if error}<span class="text-danger">{error}</span>{/if}
</div>
