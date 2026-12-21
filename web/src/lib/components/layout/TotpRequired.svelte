<script lang="ts">
	// Shown instead of a workspace page when the workspace requires two-factor sign-in and the user
	// has it off (S18-WS-2): the hub refuses the workspace's routes until it is on. Other workspaces
	// work as usual.
	import ShieldCheck from '@lucide/svelte/icons/shield-check';
	import { t } from '#lib/i18n/index.svelte.js';
	import { card } from '#lib/components/common/styles.js';
	import { buttonVariants } from '#lib/components/ui/button/index.js';

	type Props = { name: string };
	let { name }: Props = $props();
</script>

<svelte:head><title>{t('shell.totp.title')} · Watchet</title></svelte:head>

<div class="mx-auto mt-16 max-w-[30rem] {card} p-6">
	<div
		class="mb-4 grid size-10 place-items-center rounded-lg border border-border-subtle bg-surface-raised text-text-tertiary"
	>
		<ShieldCheck class="size-4.5" aria-hidden="true" />
	</div>
	<h1 class="text-lg font-semibold">{t('shell.totp.title')}</h1>
	<p class="mt-1 text-[0.8125rem] text-text-secondary">{t('shell.totp.text', { name })}</p>
	<div class="mt-6 flex gap-2">
		<a href="/account" class={buttonVariants({ variant: 'default', size: 'default' })}>
			{t('shell.totp.turn_on')}
		</a>
		<a href="/?pick" class={buttonVariants({ variant: 'outline', size: 'default' })}>
			{t('shell.noaccess.back')}
		</a>
	</div>
</div>
