<script lang="ts">
	// The problem count of a sidebar row; a dot in the collapsed sidebar.
	import { tones } from '#lib/components/common/styles.js';
	import { tn } from '#lib/i18n/index.svelte.js';
	import { compactCount, type NavBadge } from './badges.js';

	type Props = { badge: NavBadge | undefined; collapsed: boolean };
	let { badge, collapsed }: Props = $props();
</script>

{#if badge}
	<span class="sr-only">, {tn('shell.badge', badge.count)}</span>
	{#if collapsed}
		<span
			class="absolute top-1.5 right-2 size-1.5 rounded-full {tones[badge.tone].fill}"
			aria-hidden="true"
		></span>
	{:else}
		<span
			class="ml-auto rounded-full px-1.5 text-[0.6875rem] leading-[1.125rem] font-semibold tabular-nums {tones[
				badge.tone
			].tint} {tones[badge.tone].text}"
			aria-hidden="true"
		>
			{compactCount(badge.count)}
		</span>
	{/if}
{/if}
