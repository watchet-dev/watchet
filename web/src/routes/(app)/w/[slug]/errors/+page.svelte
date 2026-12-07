<script lang="ts">
	// Errors: project cards and the issues of every project (spec 4.11, "/errors").
	import Bug from '@lucide/svelte/icons/bug';
	import Plus from '@lucide/svelte/icons/plus';
	import type { PageProps } from './$types';
	import { all, api, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Project, ProjectDetail } from '#lib/api/types/errors.js';
	import ErrorState from '#lib/components/errors/ErrorState.svelte';
	import IssueTable from '#lib/components/errors/IssueTable.svelte';
	import NewProjectDialog from '#lib/components/errors/NewProjectDialog.svelte';
	import ProjectCard from '#lib/components/errors/ProjectCard.svelte';
	import { btn, card } from '#lib/components/errors/ui.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';

	let { params }: PageProps = $props();
	const slug = $derived(params.slug);
	const canWrite = $derived(auth.role(slug) === 'developer');

	const projects = $derived(
		poll(async () => {
			const list = await all<Project>(ws(slug, '/errors/projects'));
			return Promise.all(
				list.map((p) => api.get<ProjectDetail>(ws(slug, `/errors/projects/${p.id}`)))
			);
		}, 30_000)
	);
	$effect(() => projects.start());

	let creating = $state(false);
</script>

<div class="space-y-6">
	<header class="flex items-start gap-4">
		<div class="min-w-0 flex-1">
			<h1 class="text-2xl font-semibold">{t('errors.title')}</h1>
			<p class="text-sm text-text-secondary">{t('errors.subtitle')}</p>
		</div>
		{#if canWrite && projects.data?.length}
			<button type="button" class={btn('secondary')} onclick={() => (creating = true)}>
				<Plus class="size-4" />{t('errors.new.button')}
			</button>
		{/if}
	</header>

	{#if projects.error && !projects.data}
		<ErrorState error={projects.error} onretry={projects.refresh} />
	{:else if !projects.data}
		<div class="grid grid-cols-3 gap-4" aria-busy="true">
			{#each [1, 2, 3] as i (i)}<div class="{card} h-36 animate-pulse"></div>{/each}
		</div>
	{:else if !projects.data.length}
		<div class="{card} flex flex-col items-center px-6 py-16 text-center">
			<Bug class="mb-3 size-6 text-text-tertiary" />
			<h2 class="font-semibold">{t('errors.empty.title')}</h2>
			<p class="mt-1 max-w-md text-sm text-text-secondary">{t('errors.empty.text')}</p>
			{#if canWrite}
				<button
					type="button"
					class={btn('primary', 'md', 'mt-5')}
					onclick={() => (creating = true)}
				>
					<Plus class="size-4" />{t('errors.empty.create')}
				</button>
			{:else}
				<p class="mt-3 text-sm text-text-tertiary">{t('errors.empty.observer')}</p>
			{/if}
		</div>
	{:else}
		<div class="grid grid-cols-3 gap-4">
			{#each projects.data as p (p.id)}
				<ProjectCard {slug} project={p} {canWrite} onchanged={projects.refresh} />
			{/each}
		</div>
		<div class="space-y-3">
			<h2 class="text-lg font-semibold">{t('errors.issues')}</h2>
			<IssueTable {slug} projects={projects.data} {canWrite} />
		</div>
	{/if}
</div>

<NewProjectDialog bind:open={creating} {slug} oncreated={projects.refresh} />
