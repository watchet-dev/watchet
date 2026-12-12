<script lang="ts">
	// docs/design/app.md "Toasts": bottom right, level 2 surface, 360 px, 16 px status icon; success
	// and info close after 5 s, errors stay until closed (the caller passes `duration: Infinity`,
	// see common/toast.ts). Dark only, so the theme is fixed.
	import { Toaster as Sonner, type ToasterProps as SonnerProps } from 'svelte-sonner';
	import LoaderCircle from '@lucide/svelte/icons/loader-circle';
	import CircleCheck from '@lucide/svelte/icons/circle-check';
	import CircleX from '@lucide/svelte/icons/circle-x';
	import Info from '@lucide/svelte/icons/info';
	import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

	let { ...restProps }: SonnerProps = $props();
</script>

<Sonner
	theme="dark"
	position="bottom-right"
	duration={5000}
	gap={8}
	closeButton
	class="toaster group"
	style="--width: 360px; --normal-bg: var(--color-surface-raised); --normal-text: var(--color-text-primary); --normal-border: var(--color-border-default); --border-radius: 8px;"
	toastOptions={{
		classes: {
			toast:
				'!items-start !gap-3 !px-4 !py-3 !font-sans !shadow-[0_0.5rem_1.5rem_-8px_#000000b3,inset_0_1px_0_#ffffff0a]',
			title: '!text-[0.8125rem] !leading-[1.125rem] !font-semibold',
			description: '!mt-0.5 !text-[0.8125rem] !leading-5 !text-text-secondary',
			icon: '!mt-px',
			closeButton:
				'!border-border-default !bg-surface-raised !text-text-tertiary hover:!text-text-primary'
		}
	}}
	{...restProps}
>
	{#snippet loadingIcon()}<LoaderCircle class="size-4 animate-spin text-text-tertiary" />{/snippet}
	{#snippet successIcon()}<CircleCheck class="size-4 text-success" />{/snippet}
	{#snippet errorIcon()}<CircleX class="size-4 text-danger" />{/snippet}
	{#snippet infoIcon()}<Info class="size-4 text-info" />{/snippet}
	{#snippet warningIcon()}<TriangleAlert class="size-4 text-warning" />{/snippet}
</Sonner>
