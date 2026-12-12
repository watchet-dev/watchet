<script lang="ts">
	// Confirm-password dialog for dangerous actions (stage-0 spec, "Common rules"; 04-security.md
	// "Confirm tokens"): exchanges the password for a token, then runs `onconfirm(token)`. A thin
	// wrapper over ConfirmDialog, kept for its callers.
	import type { Snippet } from 'svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import ConfirmDialog from './ConfirmDialog.svelte';

	type Props = {
		open: boolean;
		title: string;
		action: string;
		target: string;
		confirmLabel: string;
		danger?: boolean;
		onconfirm: (token: string) => Promise<void>;
		children?: Snippet;
	};
	let {
		open = $bindable(),
		title,
		action,
		target,
		confirmLabel,
		danger = false,
		onconfirm,
		children
	}: Props = $props();
</script>

<ConfirmDialog
	bind:open
	{title}
	description={children ? undefined : t('shell.confirm.text')}
	{confirmLabel}
	tone={danger ? 'danger' : 'primary'}
	confirmAction={{ action, target }}
	onconfirm={(token: string | undefined) => onconfirm(token ?? '')}
>
	{#if children}<p class="text-[0.8125rem] text-text-secondary">{@render children()}</p>{/if}
</ConfirmDialog>
