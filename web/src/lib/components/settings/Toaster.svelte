<script lang="ts">
	// Toast stack, bottom right. Render once per page; the store is shared.
	import CircleCheck from '@lucide/svelte/icons/circle-check';
	import CircleX from '@lucide/svelte/icons/circle-x';
	import Info from '@lucide/svelte/icons/info';
	import X from '@lucide/svelte/icons/x';
	import { toasts } from './toast.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';

	const icons = { success: CircleCheck, error: CircleX, info: Info };
	const colors = { success: 'text-success', error: 'text-danger', info: 'text-info' };
</script>

<div class="fixed right-6 bottom-6 z-[60] flex w-[360px] flex-col gap-2" aria-live="polite">
	{#each toasts.items as x (x.id)}
		{@const Icon = icons[x.tone]}
		<div
			role={x.tone === 'error' ? 'alert' : 'status'}
			class="flex items-start gap-3 rounded-lg border border-border-default bg-surface-raised px-4 py-3 shadow-lg"
		>
			<Icon class="mt-0.5 size-4 shrink-0 {colors[x.tone]}" />
			<div class="min-w-0 flex-1">
				<p class="text-[13px] leading-[18px] font-medium">{x.title}</p>
				{#if x.text}<p class="mt-0.5 text-[13px] text-text-secondary">{x.text}</p>{/if}
			</div>
			<button
				type="button"
				aria-label={t('settings.close')}
				class="cursor-pointer text-text-tertiary hover:text-text-primary"
				onclick={() => toasts.dismiss(x.id)}
			>
				<X class="size-4" />
			</button>
		</div>
	{/each}
</div>
