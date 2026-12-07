<script lang="ts">
	// DESIGN.md "Buttons". A temporary local primitive until the shared ui/button lands.
	import type { Snippet } from 'svelte';
	import type { HTMLButtonAttributes } from 'svelte/elements';
	import LoaderCircle from '@lucide/svelte/icons/loader-circle';
	import { cn } from '#lib/utils.js';

	type Variant = 'primary' | 'secondary' | 'ghost' | 'danger';
	type Props = HTMLButtonAttributes & {
		variant?: Variant;
		size?: 'sm' | 'md' | 'lg';
		href?: string;
		pending?: boolean;
		children: Snippet;
	};

	let {
		variant = 'secondary',
		size = 'md',
		href,
		pending = false,
		class: klass,
		children,
		disabled,
		type = 'button',
		...rest
	}: Props = $props();

	const variants: Record<Variant, string> = {
		primary: 'bg-inverse text-on-inverse hover:bg-inverse-hover active:bg-inverse-pressed',
		secondary:
			'border border-border-default text-text-primary hover:border-border-strong hover:bg-fill-hover',
		ghost: 'text-text-secondary hover:bg-fill-hover hover:text-text-primary',
		danger: 'border border-danger-edge bg-danger-tint text-danger hover:border-danger'
	};
	const sizes = {
		sm: 'h-7 px-2.5 text-[13px]',
		md: 'h-8 px-3 text-[13px]',
		lg: 'h-9 px-3.5 text-sm'
	};
	const cls = $derived(
		cn(
			'inline-flex shrink-0 items-center justify-center gap-1.5 rounded-sm leading-[18px] font-medium whitespace-nowrap transition-colors disabled:pointer-events-none disabled:opacity-40',
			variants[variant],
			sizes[size],
			klass
		)
	);
</script>

{#if href}
	<a {href} class={cls}>{@render children()}</a>
{:else}
	<button {type} class={cls} disabled={disabled || pending} aria-busy={pending} {...rest}>
		{#if pending}<LoaderCircle class="size-3.5 animate-spin" />{/if}
		{@render children()}
	</button>
{/if}
