<script lang="ts">
	// Underline tabs (docs/design/app.md "Tabs") with optional counts. With `param` the active tab
	// is mirrored into `?<param>=` so a reload or a shared link opens the same tab.
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { tabClass } from '#lib/components/ui/tabs/index.js';

	type Props = {
		tabs: { id: string; label: string; count?: number | null }[];
		active: string;
		param?: string;
		class?: string;
	};
	let { tabs, active = $bindable(), param, class: cls }: Props = $props();

	function handleSelect(id: string) {
		active = id;
		if (!param) return;
		const url = new URL(page.url.href);
		url.searchParams.set(param, id);
		void goto(url.pathname + url.search, { replace: true, shallow: true });
	}
</script>

<div role="tablist" class={['flex items-end gap-6 border-b border-line', cls]}>
	{#each tabs as tab (tab.id)}
		<button
			type="button"
			role="tab"
			aria-selected={active === tab.id}
			class={tabClass}
			onclick={() => handleSelect(tab.id)}
		>
			{tab.label}
			{#if tab.count != null}
				<span class="font-mono text-[0.6875rem] font-normal text-text-muted">{tab.count}</span>
			{/if}
		</button>
	{/each}
</div>
