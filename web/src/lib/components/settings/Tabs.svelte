<script lang="ts">
	// Underline tabs synced with `?tab=` so a reload or a shared link opens the same tab.
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { cn } from '#lib/utils.js';

	type Props = { tabs: { id: string; label: string }[]; active: string };
	let { tabs, active = $bindable() }: Props = $props();

	function handleSelect(id: string) {
		active = id;
		const url = new URL(page.url.href);
		url.searchParams.set('tab', id);
		void goto(url.pathname + url.search, { replace: true, shallow: true });
	}
</script>

<div role="tablist" class="mb-5 flex gap-6 border-b border-line">
	{#each tabs as tab (tab.id)}
		<button
			type="button"
			role="tab"
			aria-selected={active === tab.id}
			class={cn(
				'-mb-px flex h-10 cursor-pointer items-center border-b-2 text-sm font-medium transition-colors',
				active === tab.id
					? 'border-brand-blue text-text-primary'
					: 'border-transparent text-text-tertiary hover:text-text-primary'
			)}
			onclick={() => handleSelect(tab.id)}
		>
			{tab.label}
		</button>
	{/each}
</div>
