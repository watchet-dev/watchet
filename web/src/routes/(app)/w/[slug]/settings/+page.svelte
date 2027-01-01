<script lang="ts">
	// Workspace settings: Members, Invites, Audit log, and for the owner API tokens (S26-OWN-1) and Security (S18-WS-1).
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import type { WorkspaceSummary } from '#lib/components/settings/workspace.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import AuditTab from '#lib/components/settings/AuditTab.svelte';
	import InvitesTab from '#lib/components/settings/InvitesTab.svelte';
	import MembersTab from '#lib/components/settings/MembersTab.svelte';
	import SecurityTab from '#lib/components/settings/SecurityTab.svelte';
	import TokensTab from '#lib/components/settings/TokensTab.svelte';
	import Callout from '#lib/components/common/Callout.svelte';
	import PageHeader from '#lib/components/common/PageHeader.svelte';
	import Tabs from '#lib/components/common/Tabs.svelte';
	import { resolveWorkspace } from '#lib/components/settings/workspace.js';

	const slug = $derived(page.params.slug ?? '');
	const role = $derived(auth.role(slug));
	const canInvite = $derived(auth.can(slug, 'invites.manage'));

	let workspace = $state<WorkspaceSummary | null>(null);
	$effect(() => {
		const s = slug;
		// Runs again when /me reloads: the known workspace stays until the answer, or an open dialog would go.
		if (untrack(() => workspace?.slug) !== s) workspace = null;
		resolveWorkspace(s).then(
			(w) => {
				if (s === slug) workspace = w;
			},
			() => {}
		);
	});

	const tabs = $derived([
		{ id: 'members', label: t('settings.tab.members') },
		...(canInvite ? [{ id: 'invites', label: t('settings.tab.invites') }] : []),
		{ id: 'audit', label: t('settings.tab.audit') },
		...(role === 'owner'
			? [
					{ id: 'tokens', label: t('settings.tab.tokens') },
					{ id: 'security', label: t('settings.tab.security') }
				]
			: [])
	]);
	let active = $state(page.url.searchParams.get('tab') ?? 'members');
	const current = $derived(tabs.some((x) => x.id === active) ? active : 'members');
</script>

<div class="max-w-[75rem]">
	<PageHeader
		title={t('settings.title')}
		subtitle={workspace ? t('settings.subtitle', { name: workspace.name }) : undefined}
	/>
	{#if workspace?.status === 'suspended'}
		<div class="mb-5"><Callout tone="warning">{t('settings.suspended')}</Callout></div>
	{/if}
	{#if role === 'observer'}
		<div class="mb-5"><Callout>{t('settings.read_only')}</Callout></div>
	{/if}
	<Tabs class="mb-5" {tabs} bind:active param="tab" />
	{#key slug}
		{#if current === 'members'}
			<MembersTab {slug} wsId={workspace?.id ?? null} selfId={auth.me?.user.id ?? ''} />
		{:else if current === 'invites'}
			<InvitesTab {slug} wsId={workspace?.id ?? null} />
		{:else if current === 'tokens'}
			<TokensTab {slug} />
		{:else if current === 'security'}
			<SecurityTab {slug} />
		{:else}
			<AuditTab {slug} />
		{/if}
	{/key}
</div>
