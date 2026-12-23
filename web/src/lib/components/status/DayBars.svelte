<script lang="ts">
	// One bar per day with its text on hover or tap. The label is `fixed`, so no box cuts it off.
	import { toneColor } from '#lib/components/sites/chart.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { Bar } from './public.js';

	type Props = { bars: Bar[]; label: string };
	let { bars, label }: Props = $props();
	let hover = $state<number | null>(null);
	let anchor = $state({ x: 0, y: 0 });
	const cur = $derived(hover == null ? null : bars[hover]);

	function handleEnter(e: MouseEvent & { currentTarget: HTMLElement }, i: number) {
		const r = e.currentTarget.getBoundingClientRect();
		// Half of the widest label stays inside the window on both sides.
		const edge = Math.min(112, innerWidth / 2);
		hover = i;
		anchor = { x: Math.min(Math.max(r.left + r.width / 2, edge), innerWidth - edge), y: r.top };
	}
</script>

<svelte:window onscrollcapture={() => (hover = null)} />

<div>
	<div
		class="flex h-8 items-stretch {bars.length > 30 ? 'gap-px sm:gap-0.5' : 'gap-0.5 sm:gap-1'}"
		role="list"
		aria-label={label}
		onmouseleave={() => (hover = null)}
	>
		{#each bars as b, i (b.key)}
			<span
				role="listitem"
				aria-label="{b.day}: {b.text}"
				class="flex min-w-0 flex-1 items-end hover:brightness-125"
				onmouseenter={(e) => handleEnter(e, i)}
			>
				<span
					class="w-full rounded-xs"
					style:height="{b.height * 100}%"
					style:background={b.tone ? toneColor[b.tone] : 'var(--color-track)'}
				></span>
			</span>
		{/each}
	</div>
	<div class="mt-1.5 flex justify-between text-xs text-text-muted" aria-hidden="true">
		<span>{t('status.page.days_ago', { n: bars.length })}</span>
		<span>{t('status.page.today')}</span>
	</div>
	{#if cur}
		<div
			class="pointer-events-none fixed z-50 w-max max-w-56 -translate-x-1/2 -translate-y-full rounded-md border border-border-strong bg-surface-raised px-2.5 py-1.5 text-xs"
			style:left="{anchor.x}px"
			style:top="{anchor.y - 8}px"
			aria-hidden="true"
		>
			<div class="text-text-tertiary">{cur.day}</div>
			<div class="tabular-nums">{cur.text}</div>
		</div>
	{/if}
</div>
