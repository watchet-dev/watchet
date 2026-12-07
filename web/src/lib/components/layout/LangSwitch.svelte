<script lang="ts">
	// en / ru segmented switch: applies at once, saved to the account (PATCH /account).
	import type { Lang } from '#lib/api/types/core.js';
	import { i18n, t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { cn } from '#lib/utils.js';

	type Props = { onerror?: (e: unknown) => void; class?: string };
	let { onerror, class: cls }: Props = $props();

	const langs: { id: Lang; short: string; name: string }[] = [
		{ id: 'en', short: 'EN', name: 'English' },
		{ id: 'ru', short: 'RU', name: 'Русский' }
	];

	async function pick(lang: Lang) {
		if (lang === i18n.lang) return;
		try {
			await auth.setLang(lang);
		} catch (e) {
			onerror?.(e);
		}
	}
</script>

<div
	role="radiogroup"
	aria-label={t('shell.language')}
	class={cn('inline-flex rounded-md border border-border-default p-0.5', cls)}
>
	{#each langs as l (l.id)}
		<button
			type="button"
			role="radio"
			aria-checked={i18n.lang === l.id}
			lang={l.id}
			title={l.name}
			class={[
				'h-6 rounded-sm px-2 text-xs font-semibold transition-colors',
				i18n.lang === l.id
					? 'bg-surface-selected text-text-primary'
					: 'text-text-muted hover:text-text-primary'
			]}
			onclick={() => pick(l.id)}
		>
			{l.short}
		</button>
	{/each}
</div>
