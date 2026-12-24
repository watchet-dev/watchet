<script lang="ts">
	// /status/[code]/[[name]] (S21-UI-2): a status page for visitors, signed out, read again every minute. It speaks
	// the language the page sets or the visitor's browser has, which does not become the choice for the rest of the app.
	import { onDestroy } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api, ApiError } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { PublicPage } from '#lib/api/types/status.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import { pagePath } from '#lib/components/status/form.js';
	import { pageLang, pageTime } from '#lib/components/status/public.js';
	import PublicView from '#lib/components/status/PublicView.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { i18n, t } from '#lib/i18n/index.svelte.js';

	const code = $derived(page.params.code ?? '');
	const res = poll(
		(signal) => api.get<PublicPage>(`/status/${encodeURIComponent(code)}`, { signal }),
		60_000
	);
	$effect(() => res.start());
	const missing = $derived(res.error instanceof ApiError && res.error.status === 404);

	const own = i18n.lang;
	function speak(lang: typeof own) {
		i18n.lang = lang;
		document.documentElement.lang = lang;
	}
	$effect(() => {
		speak(pageLang(res.data?.lang ?? 'auto', navigator.languages));
	});
	onDestroy(() => speak(own));

	// The code finds the page, so an address with no name or a wrong one opens it too: show the right one (S21-PG-1).
	$effect(() => {
		if (!res.data) return;
		const path = pagePath({ code, slug: res.data.slug });
		if (location.pathname !== path) void goto(path, { replace: true, shallow: true });
	});
</script>

<svelte:head>
	<title>{missing ? t('status.page.not_found') : (res.data?.title ?? t('nav.status'))}</title>
</svelte:head>

<main class="mx-auto flex w-full max-w-3xl flex-col gap-6 px-4 py-8 sm:py-12">
	{#if missing}
		<Card.Root>
			<EmptyState title={t('status.page.not_found')} text={t('status.page.not_found_text')} />
		</Card.Root>
	{:else if res.data}
		{#if res.error}
			<Callout tone="warning">
				{t('status.page.stale', { time: pageTime(res.data.built_ms, res.data.time_zone) })}
			</Callout>
		{/if}
		<PublicView view={res.data} />
	{:else if res.error}
		{#snippet retry()}
			<Button variant="outline" onclick={res.refresh}>{t('common.retry')}</Button>
		{/snippet}
		<Card.Root>
			<EmptyState
				title={t('status.page.failed')}
				text={t('status.page.failed_text')}
				actions={retry}
			/>
		</Card.Root>
	{:else}
		<Skeleton class="h-8 w-1/2" />
		<Skeleton class="h-20 rounded-xl" />
		<Skeleton class="h-96 rounded-xl" />
	{/if}
</main>
