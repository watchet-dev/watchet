<script lang="ts">
	// Event pager (spec 4.11): oldest / older / newer / latest over the stored events (newest first),
	// with the "new events" pill when the polled count grew.
	import ChevronLeft from '@lucide/svelte/icons/chevron-left';
	import ChevronRight from '@lucide/svelte/icons/chevron-right';
	import ChevronsLeft from '@lucide/svelte/icons/chevrons-left';
	import ChevronsRight from '@lucide/svelte/icons/chevrons-right';
	import type { EventItem } from '#lib/api/types/errors.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { dateTime } from './format.js';
	import { btn } from './ui.js';

	type Props = {
		events: EventItem[];
		current: string;
		newCount: number;
		onpick: (id: string) => void;
		onshownew: () => void;
	};
	let { events, current, newCount, onpick, onshownew }: Props = $props();

	const i = $derived(
		Math.max(
			0,
			events.findIndex((e) => e.id === current)
		)
	);
	const ev = $derived(events[i]);
	const last = $derived(events.length - 1);
	const go = (j: number) => onpick(events[j].id);
	const icon = btn('secondary', 'sm', 'w-7 px-0');
</script>

<div class="flex items-center gap-3">
	<div class="min-w-0 flex-1 text-sm">
		<span class="font-medium">
			{t('errors.pager.event', { n: events.length - i, total: events.length })}
		</span>
		{#if ev}
			<span class="text-text-tertiary">
				· {dateTime(ev.ts_ms)} · <span class="font-mono text-xs">{ev.id.slice(0, 12)}</span>
			</span>
		{/if}
	</div>
	{#if newCount}
		<button type="button" class={btn('secondary', 'sm', 'rounded-full')} onclick={onshownew}>
			{tn('errors.pager.new', newCount)}
		</button>
	{/if}
	<div class="flex gap-1">
		<button
			type="button"
			class={icon}
			disabled={i >= last}
			onclick={() => go(last)}
			title={t('errors.pager.oldest')}
			aria-label={t('errors.pager.oldest')}
		>
			<ChevronsLeft class="size-4" />
		</button>
		<button
			type="button"
			class={icon}
			disabled={i >= last}
			onclick={() => go(i + 1)}
			title={t('errors.pager.older')}
			aria-label={t('errors.pager.older')}
		>
			<ChevronLeft class="size-4" />
		</button>
		<button
			type="button"
			class={icon}
			disabled={i <= 0}
			onclick={() => go(i - 1)}
			title={t('errors.pager.newer')}
			aria-label={t('errors.pager.newer')}
		>
			<ChevronRight class="size-4" />
		</button>
		<button
			type="button"
			class={icon}
			disabled={i <= 0}
			onclick={() => go(0)}
			title={t('errors.pager.latest')}
			aria-label={t('errors.pager.latest')}
		>
			<ChevronsRight class="size-4" />
		</button>
	</div>
</div>
