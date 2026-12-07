<script lang="ts">
	// en / ru segmented switch: applies at once, saved to the account (PATCH /account).
	import type { Lang } from '#lib/api/types/core.js';
	import { i18n, t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import Segmented from '#lib/components/common/Segmented.svelte';

	type Props = { onerror?: (e: unknown) => void; class?: string };
	let { onerror, class: cls }: Props = $props();

	const langs: { id: Lang; short: string }[] = [
		{ id: 'en', short: 'EN' },
		{ id: 'ru', short: 'RU' }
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

<Segmented
	items={langs.map((l) => ({ id: l.id, label: l.short }))}
	bind:value={() => i18n.lang, (v: string) => void pick(v === 'ru' ? 'ru' : 'en')}
	label={t('shell.language')}
	class={cls}
/>
