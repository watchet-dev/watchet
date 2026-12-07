<script lang="ts">
	// Stack trace (spec 4.11): chained exceptions stacked (outermost first), App / Full / Raw. App folds
	// runs of library frames into one expandable row; Raw shows the event JSON (built only when
	// opened) with copy.
	import ChevronRight from '@lucide/svelte/icons/chevron-right';
	import type { EventDetail } from '#lib/api/types/errors.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import CodeBlock from './CodeBlock.svelte';
	import FrameView from './FrameView.svelte';
	import { frameRows } from './logic.js';
	import { card } from './ui.js';

	type Props = { detail: EventDetail };
	let { detail }: Props = $props();

	type Mode = 'app' | 'full' | 'raw';
	let mode = $state<Mode>('app');
	let unfolded = $state<string[]>([]);
	const chain = $derived([...(detail.exceptions ?? [])].reverse());
</script>

<section class="{card} p-5">
	<div class="mb-4 flex items-center gap-3">
		<h2 class="flex-1 font-semibold">{t('errors.trace.title')}</h2>
		<div class="flex h-8 items-center rounded-sm border border-border-default p-0.5" role="tablist">
			{#each ['app', 'full', 'raw'] as const as m (m)}
				<button
					type="button"
					role="tab"
					aria-selected={mode === m}
					class="h-full rounded-xs px-2.5 text-sm transition-colors {mode === m
						? 'bg-surface-selected text-text-primary'
						: 'text-text-tertiary hover:text-text-primary'}"
					onclick={() => (mode = m)}
				>
					{t(`errors.trace.${m}`)}
				</button>
			{/each}
		</div>
	</div>

	{#if mode === 'raw'}
		<CodeBlock code={JSON.stringify(detail, null, 2)} />
	{:else if !chain.length}
		<p class="text-sm text-text-secondary">{t('errors.trace.none')}</p>
	{:else}
		<div class="space-y-4">
			{#each chain as ex, ei (ei)}
				<div>
					<div class="mb-2 text-sm">
						<span class="font-medium">{ex.type ?? t('errors.trace.error')}</span>
						{#if ex.value}<span class="wrap-anywhere text-text-secondary">: {ex.value}</span>{/if}
						{#if ex.mechanism?.handled === false}
							<span class="ml-2 text-xs text-danger">{t('errors.trace.unhandled')}</span>
						{/if}
					</div>
					{#if ex.frames?.length}
						<div class="overflow-hidden rounded-lg border border-border-subtle bg-canvas">
							{#each frameRows(ex.frames, mode === 'app') as row (row.key)}
								{#if row.kind === 'frame'}
									<FrameView frame={row.frame} />
								{:else if unfolded.includes(`${ei}:${row.key}`)}
									{#each row.frames as f, fi (fi)}<FrameView frame={f} />{/each}
								{:else}
									<button
										type="button"
										class="flex w-full items-center gap-2 border-t border-border-subtle px-3 py-2 text-left font-mono text-xs text-text-tertiary first:border-t-0 hover:bg-fill-hover"
										onclick={() => (unfolded = [...unfolded, `${ei}:${row.key}`])}
									>
										<ChevronRight class="size-3.5" />{tn('errors.trace.library', row.frames.length)}
									</button>
								{/if}
							{/each}
						</div>
					{/if}
				</div>
			{/each}
		</div>
	{/if}
</section>
