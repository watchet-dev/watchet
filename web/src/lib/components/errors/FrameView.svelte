<script lang="ts">
	import { Button } from '#lib/components/ui/button/index.js';
	// One stack frame: file, function and line; context lines in monospace with the hit line marked.
	// In-app frames start expanded, library frames collapsed.
	import ChevronRight from '@lucide/svelte/icons/chevron-right';
	import type { Frame } from '#lib/api/types/errors.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { frameFile, frameLines } from './logic.js';

	type Props = { frame: Frame };
	let { frame }: Props = $props();

	// Starts from the frame kind and resets when another frame is shown; the user toggles it.
	let open = $derived(frame.in_app);
	const lines = $derived(frameLines(frame));
</script>

<div class="border-t border-border-subtle first:border-t-0">
	<Button
		variant="ghost"
		class="h-auto w-full justify-start rounded-none px-3 py-2 text-left font-mono text-xs font-normal"
		aria-expanded={open}
		disabled={!lines.length}
		onclick={() => (open = !open)}
	>
		<ChevronRight
			class="size-3.5 shrink-0 text-text-tertiary transition-transform {open
				? 'rotate-90'
				: ''} {lines.length ? '' : 'invisible'}"
		/>
		<span class="min-w-0 truncate {frame.in_app ? 'text-text-primary' : 'text-text-tertiary'}">
			{frameFile(frame)}
			{#if frame.function}
				<span class="text-text-tertiary">{t('errors.trace.in')}</span>
				<span class={frame.in_app ? 'text-text-secondary' : ''}>{frame.function}</span>
			{/if}
		</span>
		{#if frame.lineno}
			<span class="ml-auto shrink-0 text-text-muted">
				{t('errors.trace.line', { n: frame.lineno })}{frame.colno ? `:${frame.colno}` : ''}
			</span>
		{/if}
	</Button>
	{#if open && lines.length}
		<pre
			class="overflow-x-auto border-t border-border-subtle py-1 font-mono text-xs leading-6">{#each lines as l (l.n)}<div
					class="flex border-l-2 {l.hit
						? 'border-danger bg-danger-tint text-text-primary'
						: 'border-transparent text-text-secondary'}"><span
						class="w-12 shrink-0 pr-3 text-right text-text-muted select-none">{l.n}</span
					><span class="pr-4">{l.text}</span></div>{/each}</pre>
	{/if}
</div>
