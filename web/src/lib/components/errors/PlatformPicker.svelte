<script lang="ts">
	// Platform as chips (no native select). PHP is folded into Laravel/PHP for the user; the API keeps
	// both values, and an existing 'php' project shows as selected on that chip.
	import type { Platform } from '#lib/api/types/errors.js';
	import { t } from '#lib/i18n/index.svelte.js';

	type Props = { value: Platform; disabled?: boolean };
	let { value = $bindable(), disabled = false }: Props = $props();

	const CHOICES: Platform[] = ['laravel', 'javascript', 'node', 'python', 'go', 'other'];
	const shown = $derived(value === 'php' ? 'laravel' : value);
</script>

<div class="flex flex-wrap gap-1.5" role="radiogroup">
	{#each CHOICES as p (p)}
		<button
			type="button"
			role="radio"
			aria-checked={shown === p}
			{disabled}
			class="h-8 rounded-sm border px-3 text-sm transition-colors disabled:opacity-40 {shown === p
				? 'border-focus-ring bg-info-tint text-text-primary'
				: 'border-border-default text-text-secondary hover:border-border-strong hover:bg-fill-hover hover:text-text-primary'}"
			onclick={() => (value = p === 'laravel' && value === 'php' ? 'php' : p)}
		>
			{t(`errors.platform.${p}`)}
		</button>
	{/each}
</div>
