<script lang="ts">
	import { Button } from '#lib/components/ui/button/index.js';
	import Segmented from '#lib/components/common/Segmented.svelte';
	// Stack trace (spec 4.11): chained exceptions stacked (outermost first), App / Full / Raw. App folds
	// runs of library frames into one expandable row; Raw shows the event JSON (built only when
	// opened) with copy.
	import ChevronRight from '@lucide/svelte/icons/chevron-right';
	import type { EventDetail } from '#lib/api/types/errors.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import CodeBlock from '#lib/components/common/CodeBlock.svelte';
	import FrameView from './FrameView.svelte';
	import { frameRows } from './logic.js';
	import { card } from '#lib/components/common/styles.js';

	type Props = { detail: EventDetail };
	let { detail }: Props = $props();

	type Mode = 'app' | 'full' | 'raw';
	let mode = $state<Mode>('app');
	let unfolded = $state<string[]>([]);
	const chain = $derived([...(detail.exceptions ?? [])].reverse());
	const MODES = ['app', 'full', 'raw'] as const;
</script>

<section class="{card} p-5">
	<div class="mb-4 flex items-center gap-3">
		<h2 class="flex-1 font-semibold">{t('errors.trace.title')}</h2>
		<Segmented
			items={MODES.map((m) => ({ id: m, label: t(`errors.trace.${m}`) }))}
			bind:value={() => mode, (v: string) => (mode = MODES.find((m) => m === v) ?? mode)}
		/>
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
						{#if ex.module || ex.mechanism?.type}
							<div class="mt-0.5 flex flex-wrap gap-x-3 text-xs text-text-tertiary">
								{#if ex.module}<span>
										{t('errors.trace.module')}
										<span class="font-mono wrap-anywhere">{ex.module}</span>
									</span>{/if}
								{#if ex.mechanism?.type}<span>
										{t('errors.trace.mechanism')}
										<span class="font-mono">{ex.mechanism.type}</span>
									</span>{/if}
							</div>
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
									<Button
										variant="ghost"
										class="h-auto w-full justify-start rounded-none border-t border-border-subtle px-3 py-2 font-mono text-xs font-normal text-text-tertiary first:border-t-0"
										onclick={() => (unfolded = [...unfolded, `${ei}:${row.key}`])}
									>
										<ChevronRight class="size-3.5" />{tn('errors.trace.library', row.frames.length)}
									</Button>
								{/if}
							{/each}
						</div>
					{/if}
				</div>
			{/each}
		</div>
	{/if}
</section>
