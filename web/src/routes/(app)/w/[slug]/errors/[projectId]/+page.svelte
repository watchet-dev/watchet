<script lang="ts">
	import Tabs from '#lib/components/common/Tabs.svelte';
	// One error project: tabs Issues | Settings (spec 4.11, "/errors/[projectId]"); `?tab=settings`.
	// Observers get the Settings tab with the DSN and snippets only.
	import BackLink from '#lib/components/common/BackLink.svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import type { PageProps } from './$types';
	import { api, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { ProjectDetail } from '#lib/api/types/errors.js';
	import Badge from '#lib/components/common/StatusBadge.svelte';
	import DangerZone from '#lib/components/errors/DangerZone.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import IssueTable from '#lib/components/errors/IssueTable.svelte';
	import PrivacyHistory from '#lib/components/errors/PrivacyHistory.svelte';
	import SettingsForm from '#lib/components/errors/SettingsForm.svelte';
	import SetupGuide from '#lib/components/errors/SetupGuide.svelte';
	import UsageCard from '#lib/components/errors/UsageCard.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { card } from '#lib/components/common/styles.js';
	import MuteMenu from '#lib/components/common/MuteMenu.svelte';
	import { isMuted } from '#lib/components/common/mute.js';
	import { toast } from '#lib/components/common/toast.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import { formatStamp } from '#lib/utils/time.js';

	let { params }: PageProps = $props();
	const slug = $derived(params.slug);
	const canWrite = $derived(auth.can(slug, 'errors.projects'));
	const canTriage = $derived(auth.can(slug, 'errors.triage'));
	const tab = $derived(page.url.searchParams.get('tab') === 'settings' ? 'settings' : 'issues');

	const res = $derived(
		poll(
			(signal) =>
				api.get<ProjectDetail>(ws(slug, `/errors/projects/${params.projectId}`), { signal }),
			30_000
		)
	);
	$effect(() => res.start());
	const project = $derived(res.data);

	const handleSaved = (p: ProjectDetail) => (res.data = p);

	let muting = $state(false);
	async function handleMute(until: number | null) {
		muting = true;
		try {
			const path = ws(slug, `/errors/projects/${params.projectId}`);
			handleSaved(await api.patch<ProjectDetail>(path, { muted_until_ms: until }));
		} catch (e) {
			toast.error(t('common.mute.failed'), errorMessage(e, 'errors'));
		} finally {
			muting = false;
		}
	}
	// The issue filters stay in the URL while the Settings tab is open.
	function setTab(k: string) {
		const u = new URL(page.url.href);
		if (k === 'settings') u.searchParams.set('tab', 'settings');
		else u.searchParams.delete('tab');
		return goto(u, { replace: true, reset: false });
	}
</script>

<div class="space-y-6">
	{#if res.error && !project}
		<ErrorState scope="errors" error={res.error} onretry={res.refresh} />
	{:else if !project}
		<div class="h-16 w-80 animate-pulse rounded-lg bg-track" aria-busy="true"></div>
	{:else}
		<header class="flex items-center gap-3">
			<BackLink href={ws(slug, '/errors')} />
			<h1 class="-ml-1 truncate text-2xl font-semibold">{project.name}</h1>
			<span class="text-sm text-text-tertiary">{t(`errors.platform.${project.platform}`)}</span>
			{#if project.paused}<Badge dot={false} tone="neutral">
					{t('errors.project.paused')}
				</Badge>{/if}
			{#if isMuted(project.muted_until_ms)}
				<span class="text-sm text-text-tertiary" title={formatStamp(project.muted_until_ms)}>
					· {t('common.mute.muted')}
				</span>
			{/if}
			{#if canWrite}
				<div class="ml-auto shrink-0">
					<MuteMenu mutedUntil={project.muted_until_ms} disabled={muting} onmute={handleMute} />
				</div>
			{/if}
		</header>

		<Tabs
			tabs={[
				{ id: 'issues', label: t('errors.tab.issues') },
				{ id: 'settings', label: t('errors.tab.settings') }
			]}
			bind:active={() => tab, (v: string) => setTab(v === 'settings' ? 'settings' : 'issues')}
		/>

		{#if tab === 'issues'}
			<IssueTable {slug} projectId={project.id} projects={[project]} canWrite={canTriage} />
		{:else}
			<div class="grid grid-cols-3 items-start gap-6">
				<div class="col-span-2 space-y-6">
					<section class="{card} p-5">
						<h2 class="mb-4 font-semibold">{t('errors.settings.setup')}</h2>
						<SetupGuide {slug} {project} {canWrite} />
					</section>
					{#if canWrite}
						{#key project.updated}
							<SettingsForm {slug} {project} onsaved={handleSaved} />
						{/key}
						<DangerZone {slug} {project} onrotated={handleSaved} />
					{/if}
					<PrivacyHistory {slug} projectId={project.id} updated={project.updated} />
				</div>
				<UsageCard {project} />
			</div>
		{/if}
	{/if}
</div>
