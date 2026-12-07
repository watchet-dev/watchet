<script lang="ts">
	// One error project: tabs Issues | Settings (spec 4.11, "/errors/[projectId]"); `?tab=settings`.
	// Observers get the Settings tab with the DSN and snippets only.
	import ArrowLeft from '@lucide/svelte/icons/arrow-left';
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
	import SettingsForm from '#lib/components/errors/SettingsForm.svelte';
	import SetupGuide from '#lib/components/errors/SetupGuide.svelte';
	import UsageCard from '#lib/components/errors/UsageCard.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { card } from '#lib/components/common/styles.js';

	let { params }: PageProps = $props();
	const slug = $derived(params.slug);
	const canWrite = $derived(auth.role(slug) === 'developer');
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
	const setTab = (k: string) =>
		goto(page.url.pathname + (k === 'settings' ? '?tab=settings' : ''), {
			replace: true,
			reset: false
		});
</script>

<div class="space-y-6">
	<a
		href={ws(slug, '/errors')}
		class="inline-flex items-center gap-1.5 text-sm text-text-tertiary hover:text-text-primary"
	>
		<ArrowLeft class="size-4" />{t('errors.title')}
	</a>

	{#if res.error && !project}
		<ErrorState scope="errors" error={res.error} onretry={res.refresh} />
	{:else if !project}
		<div class="h-16 w-80 animate-pulse rounded-lg bg-track" aria-busy="true"></div>
	{:else}
		<header class="flex items-center gap-3">
			<h1 class="truncate text-2xl font-semibold">{project.name}</h1>
			<span class="text-sm text-text-tertiary">{t(`errors.platform.${project.platform}`)}</span>
			{#if project.paused}<Badge dot={false} tone="neutral">
					{t('errors.project.paused')}
				</Badge>{/if}
		</header>

		<div class="flex gap-1 border-b border-border-subtle" role="tablist">
			{#each ['issues', 'settings'] as k (k)}
				<button
					type="button"
					role="tab"
					aria-selected={tab === k}
					class="-mb-px border-b-2 px-3 pb-2.5 text-sm transition-colors {tab === k
						? 'border-text-primary text-text-primary'
						: 'border-transparent text-text-tertiary hover:text-text-primary'}"
					onclick={() => setTab(k)}
				>
					{t(`errors.tab.${k}`)}
				</button>
			{/each}
		</div>

		{#if tab === 'issues'}
			<IssueTable {slug} projectId={project.id} projects={[project]} {canWrite} />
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
				</div>
				<UsageCard {project} />
			</div>
		{/if}
	{/if}
</div>
