<script lang="ts" generics="T">
	// Pages of a list held in memory, 15 items each (utils/paginate.ts). The children snippet
	// renders the current page; the controls show only when there is more than one page.
	import type { Snippet } from 'svelte';
	import ChevronLeft from '@lucide/svelte/icons/chevron-left';
	import ChevronRight from '@lucide/svelte/icons/chevron-right';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { cn } from '#lib/utils.js';
	import { paginate, PAGE_SIZE } from '#lib/utils/paginate.js';

	type Props = { items: readonly T[]; size?: number; class?: string; children: Snippet<[T[]]> };
	let { items, size = PAGE_SIZE, class: cls, children }: Props = $props();

	let page = $state(0);
	const view = $derived(paginate(items, page, size));
</script>

{@render children(view.items)}
{#if view.pages > 1}
	<div class={cn('flex items-center justify-end gap-2 px-4 py-3', cls)}>
		<span class="mr-1 text-xs text-text-tertiary tabular-nums">
			{t('common.pager.range', { from: view.from, to: view.to, total: view.total })}
		</span>
		<Button
			size="icon-sm"
			variant="outline"
			aria-label={t('common.pager.prev')}
			disabled={view.page === 0}
			onclick={() => (page = view.page - 1)}
		>
			<ChevronLeft />
		</Button>
		<Button
			size="icon-sm"
			variant="outline"
			aria-label={t('common.pager.next')}
			disabled={view.page >= view.pages - 1}
			onclick={() => (page = view.page + 1)}
		>
			<ChevronRight />
		</Button>
	</div>
{/if}
