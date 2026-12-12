<script lang="ts">
	// "Page not found" (S0-WEB-8): any path no other route takes, inside the app shell. A guest is
	// sent to sign-in by the (app) layout first, like on every app page.
	import Compass from '@lucide/svelte/icons/compass';
	import { t } from '#lib/i18n/index.svelte.js';
	import { card } from '#lib/components/common/styles.js';
	import { buttonVariants } from '#lib/components/ui/button/index.js';
</script>

<svelte:head><title>{t('shell.notfound.title')} · Watchet</title></svelte:head>

<div class="mx-auto mt-16 max-w-[30rem] {card} p-6">
	<div class="mb-4 flex items-center justify-between">
		<div
			class="grid size-10 place-items-center rounded-lg border border-border-subtle bg-surface-raised text-text-tertiary"
		>
			<Compass class="size-4.5" aria-hidden="true" />
		</div>
		<span class="font-mono text-2xl font-semibold text-text-tertiary" aria-hidden="true">404</span>
	</div>
	<h1 class="text-lg font-semibold">{t('shell.notfound.title')}</h1>
	<p class="mt-1 text-[0.8125rem] text-text-secondary">{t('shell.notfound.text')}</p>
	<div class="mt-6">
		<a href="/" class={buttonVariants({ variant: 'outline', size: 'default' })}>
			{t('shell.notfound.home')}
		</a>
	</div>
</div>
