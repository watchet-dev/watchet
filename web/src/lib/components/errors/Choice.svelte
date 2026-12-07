<script lang="ts" generics="T extends string">
	// One-of-several as chips (no native select).
	type Props = { value: T; options: { value: T; label: string }[]; label: string };
	let { value = $bindable(), options, label }: Props = $props();
</script>

<div class="flex flex-wrap gap-1.5" role="radiogroup" aria-label={label}>
	{#each options as o (o.value)}
		<button
			type="button"
			role="radio"
			aria-checked={value === o.value}
			class="h-7 rounded-sm border px-2.5 text-xs transition-colors {value === o.value
				? 'border-focus-ring bg-info-tint text-text-primary'
				: 'border-border-default text-text-secondary hover:border-border-strong hover:bg-fill-hover hover:text-text-primary'}"
			onclick={() => (value = o.value)}
		>
			{o.label}
		</button>
	{/each}
</div>
