<script lang="ts">
	// DESIGN.md "Callout": status tint, edge border, 16 px status icon, body-sm text; an optional
	// action on the right. Danger callouts are alerts, the rest notes.
	import type { Component, Snippet } from 'svelte';
	import CircleCheck from '@lucide/svelte/icons/circle-check';
	import CircleX from '@lucide/svelte/icons/circle-x';
	import Info from '@lucide/svelte/icons/info';
	import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
	import { Alert } from '#lib/components/ui/alert/index.js';
	import { toneVariant, type Tone } from './styles.js';

	type Props = {
		tone?: Tone;
		/** Replaces the tone's icon. */
		icon?: Component;
		children: Snippet;
		action?: Snippet;
		class?: string;
	};
	let { tone = 'info', icon, children, action, class: cls }: Props = $props();

	const icons = {
		info: Info,
		success: CircleCheck,
		warning: TriangleAlert,
		danger: CircleX,
		neutral: Info
	};
	const variant = $derived(toneVariant(tone));
	const Icon = $derived(icon ?? icons[variant]);
</script>

<Alert {variant} class={cls}>
	<Icon aria-hidden="true" />
	<div class="min-w-0 flex-1">{@render children()}</div>
	{#if action}<div class="-my-1 flex shrink-0 items-center gap-2">{@render action()}</div>{/if}
</Alert>
