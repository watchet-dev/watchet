<script lang="ts">
	// Callout per DESIGN.md "Surfaces": tint fill, edge border, status icon, body-sm text.
	import type { Snippet } from 'svelte';
	import Info from '@lucide/svelte/icons/info';
	import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
	import CircleX from '@lucide/svelte/icons/circle-x';
	import { cn } from '#lib/utils.js';

	type Props = { tone?: 'info' | 'warning' | 'danger'; children: Snippet; action?: Snippet };
	let { tone = 'info', children, action }: Props = $props();

	const tones = {
		info: 'border-info-edge bg-info-tint',
		warning: 'border-warning-edge bg-warning-tint',
		danger: 'border-danger-edge bg-danger-tint'
	};
	const icons = { info: Info, warning: TriangleAlert, danger: CircleX };
	const iconColor = { info: 'text-info', warning: 'text-warning', danger: 'text-danger' };
	const Icon = $derived(icons[tone]);
</script>

<div
	role={tone === 'danger' ? 'alert' : 'note'}
	class={cn(
		'flex items-start gap-3 rounded-lg border px-4 py-3 text-[13px] leading-5',
		tones[tone]
	)}
>
	<Icon class={cn('mt-0.5 size-4 shrink-0', iconColor[tone])} />
	<div class="min-w-0 flex-1 text-text-primary">{@render children()}</div>
	{#if action}<div class="shrink-0">{@render action()}</div>{/if}
</div>
