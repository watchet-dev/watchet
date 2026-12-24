<script lang="ts">
	// One section in the customizing mode: a handle, the name and the eye (S0-NAV-5).
	import Eye from '@lucide/svelte/icons/eye';
	import EyeOff from '@lucide/svelte/icons/eye-off';
	import GripVertical from '@lucide/svelte/icons/grip-vertical';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { ShownItem } from './nav-items.js';
	import { canHide } from './nav-layout.js';

	type Props = {
		item: ShownItem;
		hidden: boolean;
		lifted: boolean;
		onstep: (by: 1 | -1, handle: HTMLElement) => void;
		ontoggle: (eye: HTMLElement) => void;
	};
	let { item, hidden, lifted, onstep, ontoggle }: Props = $props();

	const name = $derived(t(item.labelKey));
	const eye = $derived(t(hidden ? 'shell.nav.show_item' : 'shell.nav.hide_item', { name }));

	function key(e: KeyboardEvent & { currentTarget: HTMLElement }) {
		if (e.key !== 'ArrowUp' && e.key !== 'ArrowDown') return;
		e.preventDefault();
		onstep(e.key === 'ArrowUp' ? -1 : 1, e.currentTarget);
	}
</script>

<div
	class={[
		'flex h-[2.375rem] items-center rounded-lg font-medium select-none',
		lifted
			? 'cursor-grabbing bg-surface-raised shadow-[0_0.5rem_1.5rem_-8px_#000000b3] ring-1 ring-border-strong'
			: 'cursor-grab hover:bg-fill-hover',
		hidden ? 'text-text-muted' : 'text-text-secondary'
	]}
>
	<button
		type="button"
		data-handle
		class="grid h-full w-6 shrink-0 cursor-[inherit] touch-none place-items-center rounded-lg text-text-muted pointer-coarse:w-10"
		aria-label={t('shell.nav.move_item', { name })}
		title={t('shell.nav.move_help')}
		onkeydown={key}
	>
		<GripVertical class="size-3.5" aria-hidden="true" />
	</button>
	<item.icon class="size-4.25 shrink-0" aria-hidden="true" />
	<span class="ml-2 truncate">{name}</span>
	{#if canHide(item.id)}
		<button
			type="button"
			data-eye
			class="ml-auto grid h-full w-8 shrink-0 cursor-pointer place-items-center rounded-lg text-text-tertiary hover:text-text-primary pointer-coarse:w-11"
			aria-label={eye}
			title={eye}
			onclick={(e) => ontoggle(e.currentTarget)}
		>
			{#if hidden}
				<EyeOff class="size-4" aria-hidden="true" />
			{:else}
				<Eye class="size-4" aria-hidden="true" />
			{/if}
		</button>
	{/if}
</div>
