<script lang="ts">
	// Admin → Hub alerts (stage-1 A.11 "Hub alerts"): the hub's own channels, its rules (hub_health,
	// backup storage) and their delivery history, on the workspace notification components with the
	// hub scope. Hub incidents are listed on /admin/system, where hub_health links.
	import Plus from '@lucide/svelte/icons/plus';
	import { page } from '$app/state';
	import { all } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Channel } from '#lib/api/types/notifications.js';
	import PageHeader from '#lib/components/common/PageHeader.svelte';
	import Tabs from '#lib/components/common/Tabs.svelte';
	import ChannelsTab from '#lib/components/notifications/ChannelsTab.svelte';
	import HistoryTab from '#lib/components/notifications/HistoryTab.svelte';
	import RulesTab from '#lib/components/notifications/RulesTab.svelte';
	import { alertsPath } from '#lib/components/notifications/scope.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';

	const tabs = ['channels', 'rules', 'history'] as const;
	type Tab = (typeof tabs)[number];
	const toTab = (v: string | null): Tab => tabs.find((x) => x === v) ?? 'channels';
	// Local state, not page.url: Tabs mirrors the choice with a shallow navigation.
	let tab = $state<Tab>(toTab(page.url.searchParams.get('tab')));

	const channels = poll(() => all<Channel>(alertsPath(null, '/channels')), 30_000);
	$effect(() => channels.start());
	let editing = $state<Channel | null>(null);
	let adding = $state(false);
	function handleAdd() {
		editing = null;
		adding = true;
	}
</script>

<div class="max-w-[90rem]">
	<PageHeader title={t('admin.alerts.title')} subtitle={t('admin.alerts.subtitle')}>
		{#snippet actions()}
			{#if tab === 'channels' && channels.data?.length}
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
			slug={null}
			{channels}
			canWrite
		/>
	{:else if tab === 'rules'}<RulesTab slug={null} {channels} canWrite />
	{:else}<HistoryTab slug={null} {channels} />{/if}
</div>
