<script lang="ts">
	// Breadcrumbs of the event, oldest first: time, category, message (or data when there is none).
	import type { Breadcrumb } from '#lib/api/types/errors.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { clock } from './format.js';
	import { card } from '#lib/components/common/styles.js';

	type Props = { items: Breadcrumb[] };
	let { items }: Props = $props();

	const text = (b: Breadcrumb) => b.message || (b.data ? JSON.stringify(b.data) : '');
	const bad = (b: Breadcrumb) => b.level === 'error' || b.level === 'fatal';
</script>

<section class="{card} p-5">
	<h2 class="mb-3 font-semibold">{t('errors.crumbs.title')}</h2>
	{#if !items.length}
		<p class="text-sm text-text-secondary">{t('errors.crumbs.none')}</p>
	{:else}
		<ol class="max-h-96 space-y-2 overflow-y-auto font-mono text-xs">
			{#each items as b, i (i)}
				<li class="flex gap-3">
					<span class="shrink-0 text-text-muted tabular-nums">
						{b.timestamp ? clock(b.timestamp * 1000, true) : '—'}
					</span>
					<span class="min-w-0 wrap-anywhere">
						<span class="text-text-tertiary">{b.category || b.type || ''}</span>
						<span class={bad(b) ? 'text-danger' : 'text-text-primary'}>{text(b)}</span>
					</span>
				</li>
			{/each}
		</ol>
	{/if}
</section>
