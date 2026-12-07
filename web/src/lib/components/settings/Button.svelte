<script lang="ts">
	// Buttons per DESIGN.md "Buttons": primary (white, one per view), secondary, ghost, danger, success.
	import type { Snippet } from 'svelte';
	import type { HTMLButtonAttributes } from 'svelte/elements';
	import LoaderCircle from '@lucide/svelte/icons/loader-circle';
	import { cn } from '#lib/utils.js';

	type Props = HTMLButtonAttributes & {
		variant?: 'primary' | 'secondary' | 'ghost' | 'danger' | 'success';
		size?: 'sm' | 'md' | 'lg';
		loading?: boolean;
		children: Snippet;
	};
	let {
		variant = 'secondary',
		size = 'md',
		loading = false,
		disabled,
		type = 'button',
		class: klass,
		children,
		...rest
	}: Props = $props();

	const variants = {
		primary: 'bg-inverse text-on-inverse hover:bg-inverse-hover active:bg-inverse-pressed',
		secondary:
			'border border-border-default text-text-primary hover:border-border-strong hover:bg-fill-hover',
		ghost: 'text-text-secondary hover:bg-fill-hover hover:text-text-primary',
		danger: 'border border-danger-edge bg-danger-tint text-danger hover:border-danger',
		success: 'border border-success-edge bg-success-tint text-success hover:border-success'
	};
	const sizes = {
		sm: 'h-7 px-2.5 text-[13px]',
		md: 'h-8 px-3 text-[13px]',
		lg: 'h-9 px-3.5 text-sm'
	};
</script>

<button
	{type}
	disabled={disabled || loading}
	aria-busy={loading || undefined}
	class={cn(
		'inline-flex shrink-0 cursor-pointer items-center justify-center gap-1.5 rounded-md font-medium whitespace-nowrap transition-colors disabled:pointer-events-none disabled:opacity-40',
		variants[variant],
		sizes[size],
		klass
	)}
	{...rest}
>
	{#if loading}<LoaderCircle class="size-3.5 animate-spin" />{/if}
	{@render children()}
</button>
