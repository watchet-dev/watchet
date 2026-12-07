<script lang="ts">
	// Workspace settings (stage-0 spec, UI): Members, Invites, Audit log.
	import { page } from '$app/state';
	import type { WorkspaceRef } from '#lib/api/types/core.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import AuditTab from '#lib/components/settings/AuditTab.svelte';
	import InvitesTab from '#lib/components/settings/InvitesTab.svelte';
	import MembersTab from '#lib/components/settings/MembersTab.svelte';
	import Callout from '#lib/components/common/Callout.svelte';
	import PageHeader from '#lib/components/common/PageHeader.svelte';
	import Tabs from '#lib/components/common/Tabs.svelte';
	import { resolveWorkspace } from '#lib/components/settings/workspace.js';

	const slug = $derived(page.params.slug ?? '');
	const role = $derived(auth.role(slug));
	const canWrite = $derived(role === 'developer' || auth.isAdmin);

	let workspace = $state<WorkspaceRef | null>(null);
	$effect(() => {
		const s = slug;
		workspace = null;
		resolveWorkspace(s)
			.then((w) => {
				if (s === slug) workspace = w;
			})
			.catch(() => (workspace = null));
	});

	const tabs = $derived([
		{ id: 'members', label: t('settings.tab.members') },
		...(canWrite ? [{ id: 'invites', label: t('settings.tab.invites') }] : []),
		{ id: 'audit', label: t('settings.tab.audit') }
	]);
	let active = $state(page.url.searchParams.get('tab') ?? 'members');
	const current = $derived(tabs.some((x) => x.id === active) ? active : 'members');
</script>

<div class="max-w-[1200px]">
	<PageHeader
		title={t('settings.title')}
		subtitle={workspace ? t('settings.subtitle', { name: workspace.name }) : undefined}
	/>
	{#if workspace?.status === 'suspended'}
		<div class="mb-5"><Callout tone="warning">{t('settings.suspended')}</Callout></div>
	{/if}
	{#if !canWrite}
		<div class="mb-5"><Callout>{t('settings.read_only')}</Callout></div>
	{/if}
	<Tabs class="mb-5" {tabs} bind:active param="tab" />
	{#key slug}
		{#if current === 'members'}
			<MembersTab {slug} wsId={workspace?.id ?? null} {canWrite} selfId={auth.me?.user.id ?? ''} />
		{:else if current === 'invites'}
			<InvitesTab {slug} wsId={workspace?.id ?? null} />
		{:else}
			<AuditTab {slug} />
		{/if}
	{/key}
</div>
