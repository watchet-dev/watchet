<script lang="ts">
	// A failed load or action (stage-0 spec, "Common rules"): what happened, then Retry, and
	// Dismiss where the error can be put away. `scope` picks an area's own error texts.
	import CircleAlert from '@lucide/svelte/icons/circle-alert';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import { cn } from '#lib/utils.js';
	import Callout from './Callout.svelte';

	type Props = {
		/** An ApiError (or anything thrown), or a ready message. */
		error: unknown;
		onretry?: () => void;
		ondismiss?: () => void;
		compact?: boolean;
		scope?: string;
		class?: string;
	};
	let { error, onretry, ondismiss, compact = false, scope, class: cls }: Props = $props();
	const text = $derived(typeof error === 'string' ? error : errorMessage(error, scope));
</script>

<Callout tone="danger" icon={CircleAlert} class={cn(compact && 'px-3 py-2', cls)}>
	{text}
	{#snippet action()}
		{#if onretry}
			<Button variant="outline" size="sm" onclick={onretry}>{t('common.retry')}</Button>
		{/if}
		{#if ondismiss}
			<Button variant="ghost" size="sm" onclick={ondismiss}>{t('common.dismiss')}</Button>
		{/if}
	{/snippet}
</Callout>
