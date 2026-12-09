<script lang="ts">
	import Segmented from '#lib/components/common/Segmented.svelte';
	// Platform as chips (no native select). PHP is folded into Laravel/PHP for the user; the API keeps
	// both values, and an existing 'php' project shows as selected on that chip.
	import type { Platform } from '#lib/api/types/errors.js';
	import { t } from '#lib/i18n/index.svelte.js';

	type Props = { value: Platform; disabled?: boolean };
	let { value = $bindable(), disabled = false }: Props = $props();

	const CHOICES: Platform[] = ['laravel', 'javascript', 'node', 'python', 'go', 'other'];
	const shown = $derived(value === 'php' ? 'laravel' : value);
</script>

<Segmented
	items={CHOICES.map((p) => ({ id: p, label: t(`errors.platform.${p}`) }))}
	bind:value={
		() => shown,
		(v: string) => {
			const p = CHOICES.find((c) => c === v);
			if (p) value = p === 'laravel' && value === 'php' ? 'php' : p;
		}
	}
	{disabled}
	class="grid w-full grid-cols-2 sm:grid-cols-3"
/>
