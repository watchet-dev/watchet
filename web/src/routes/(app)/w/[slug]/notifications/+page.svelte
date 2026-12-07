<script lang="ts">
	// Notifications (Stage 1 A.11): Channels | Rules | History. Observers read only, targets masked by the hub.
	import { Tabs } from 'bits-ui';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { all, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Channel } from '#lib/api/types/notifications.js';
	import ChannelsTab from '#lib/components/notifications/ChannelsTab.svelte';
	import HistoryTab from '#lib/components/notifications/HistoryTab.svelte';
	import RulesTab from '#lib/components/notifications/RulesTab.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';

	const tabs = ['channels', 'rules', 'history'] as const;
	const slug = $derived(page.params.slug ?? '');
	const canWrite = $derived(auth.role(slug) === 'developer');
	const tab = $derived.by(() => {
		const v = page.url.searchParams.get('tab');
		return tabs.find((x) => x === v) ?? 'channels';
	});

	const channels = $derived.by(() => {
		const s = slug;
		return poll(() => all<Channel>(ws(s, '/channels')), 30_000);
	});
	$effect(() => channels.start());

	function handleTab(v: string) {
		const url = new URL(page.url.href);
		url.searchParams.set('tab', v);
		void goto(url.pathname + url.search, { replace: true, reset: false });
	}
</script>

<div class="mx-auto max-w-[1440px]">
	<header class="mb-6">
		<h1 class="text-xl leading-7 font-semibold tracking-[-0.015em]">{t('nav.notifications')}</h1>
		<p class="mt-1 text-[13px] leading-5 text-text-secondary">{t('notifications.intro')}</p>
	</header>

	<Tabs.Root value={tab} onValueChange={handleTab}>
		<Tabs.List class="mb-6 flex gap-6 border-b border-line">
			{#each tabs as x (x)}
				<Tabs.Trigger
					value={x}
					class="-mb-px border-b-2 border-transparent pb-2.5 text-sm font-medium text-text-tertiary hover:text-text-primary data-[state=active]:border-text-primary data-[state=active]:text-text-primary"
				>
					{t(`notifications.tab.${x}`)}
				</Tabs.Trigger>
			{/each}
		</Tabs.List>
		<Tabs.Content value="channels">
			{#if tab === 'channels'}<ChannelsTab {slug} {channels} {canWrite} />{/if}
		</Tabs.Content>
		<Tabs.Content value="rules">
			{#if tab === 'rules'}<RulesTab {slug} {channels} {canWrite} />{/if}
		</Tabs.Content>
		<Tabs.Content value="history">
			{#if tab === 'history'}<HistoryTab {slug} {channels} />{/if}
		</Tabs.Content>
	</Tabs.Root>
</div>
