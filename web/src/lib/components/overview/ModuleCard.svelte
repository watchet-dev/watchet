<script lang="ts">
	// A module tile on the right column of the overview: icon, title, state badge, headline, rows.
	import type { Component, Snippet } from 'svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import Badge from '#lib/components/common/StatusBadge.svelte';
	import { stateTone, type CardState } from './summary.js';

	type Props = {
		icon: Component;
		title: string;
		href: string;
		state: CardState | null;
		headline: string;
		sub?: string;
		children?: Snippet;
	};
	let { icon: Icon, title, href, state, headline, sub, children }: Props = $props();
</script>

<section class="rounded-xl border border-border-subtle bg-surface p-5">
	<header class="flex items-center gap-2.5">
		<Icon class="size-4 text-text-tertiary" />
		<a {href} class="text-[0.9375rem] leading-6 font-semibold hover:underline">{title}</a>
		{#if state}
			<Badge dot={false} tone={stateTone[state]} class="ml-auto">
				{t(`overview.state.${state}`)}
			</Badge>
		{/if}
	</header>
	<p class="mt-3 text-xl leading-7 font-semibold tracking-[-0.015em]">{headline}</p>
	{#if sub}<p class="mt-0.5 text-[0.8125rem] leading-5 text-text-tertiary">{sub}</p>{/if}
	{#if children}<ul class="mt-4 space-y-2.5">{@render children()}</ul>{/if}
</section>
