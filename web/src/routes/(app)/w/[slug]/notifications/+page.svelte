<script lang="ts">
	// Notifications (Stage 1 A.11): Channels | Rules | History. Observers read only, targets masked by the hub.
	import PageHeader from '#lib/components/common/PageHeader.svelte';
	import Tabs from '#lib/components/common/Tabs.svelte';
	import { page } from '$app/state';
	import { all, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Channel } from '#lib/api/types/notifications.js';
	import ChannelsTab from '#lib/components/notifications/ChannelsTab.svelte';
	import HistoryTab from '#lib/components/notifications/HistoryTab.svelte';
	import RulesTab from '#lib/components/notifications/RulesTab.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import Plus from '@lucide/svelte/icons/plus';
	import { Button } from '#lib/components/ui/button/index.js';

	const tabs = ['channels', 'rules', 'history'] as const;
	const slug = $derived(page.params.slug ?? '');
	const canWrite = $derived(auth.role(slug) === 'developer');
	type Tab = (typeof tabs)[number];
	const toTab = (v: string | null): Tab => tabs.find((x) => x === v) ?? 'channels';
	// Local state, not page.url: Tabs mirrors the choice with a shallow navigation, which leaves
	// page.url at the URL the page was opened with.
	let tab = $state<Tab>(toTab(page.url.searchParams.get('tab')));

	const channels = $derived.by(() => {
		const s = slug;
		return poll(() => all<Channel>(ws(s, '/channels')), 30_000);
	});
	$effect(() => channels.start());
	let editing = $state<Channel | null>(null);
	let adding = $state(false);
	function handleAdd() {
		editing = null;
		adding = true;
	}
</script>

<div class="mx-auto max-w-[1440px]">
	<PageHeader title={t('nav.notifications')} subtitle={t('notifications.intro')}>
		{#snippet actions()}
			{#if tab === 'channels' && canWrite && channels.data?.length}
				<Button onclick={handleAdd}>
					<Plus class="size-4" />{t('notifications.channel.add')}
				</Button>
			{/if}
		{/snippet}
	</PageHeader>

	<Tabs
		tabs={tabs.map((x) => ({ id: x, label: t(`notifications.tab.${x}`) }))}
		bind:active={() => tab, (v: string) => (tab = toTab(v))}
		param="tab"
		class="mb-6"
	/>
	{#if tab === 'channels'}<ChannelsTab
			bind:editing
			bind:dialogOpen={adding}
			{slug}
			{channels}
			{canWrite}
		/>
	{:else if tab === 'rules'}<RulesTab {slug} {channels} {canWrite} />
	{:else}<HistoryTab {slug} {channels} />{/if}
</div>
