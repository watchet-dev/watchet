<script lang="ts">
	// Issue page (spec 4.11, "/errors/issues/[id]"): header with actions, 24 h histogram, event pager
	// with `?event=` in the URL, stack trace, breadcrumbs, context, tags and their distribution.
	import { untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import type { PageProps } from './$types';
	import { ws } from '#lib/api/http.js';
	import type { IssuePatch } from '#lib/api/types/errors.js';
	import Bars from '#lib/components/errors/Bars.svelte';
	import Breadcrumbs from '#lib/components/errors/Breadcrumbs.svelte';
	import ContextPanel from '#lib/components/errors/ContextPanel.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import IssueHeader from '#lib/components/errors/IssueHeader.svelte';
	import { IssueView } from '#lib/components/errors/issueView.svelte.js';
	import Pager from '#lib/components/errors/Pager.svelte';
	import StackTrace from '#lib/components/errors/StackTrace.svelte';
	import TagDistribution from '#lib/components/errors/TagDistribution.svelte';
	import { formatNumber } from '#lib/utils/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { card } from '#lib/components/common/styles.js';

	let { params }: PageProps = $props();
	const slug = $derived(params.slug);
	const canWrite = $derived(auth.can(slug, 'errors.triage'));
	const view = $derived(new IssueView(ws(slug, '/errors'), params.id));
	const issue = $derived(view.issue.data);

	$effect(() => view.issue.start());
	$effect(() => {
		const v = view;
		untrack(() => {
			void v.loadEvents();
			void v.loadHist();
		});
	});
	const projectId = $derived(issue?.project_id);
	$effect(() => {
		if (projectId) void view.loadProject(projectId);
	});

	const current = $derived(page.url.searchParams.get('event') ?? view.events?.[0]?.id ?? null);
	$effect(() => {
		if (current) void view.loadDetail(current);
	});

	const pick = (id: string) =>
		goto(`${page.url.pathname}?event=${encodeURIComponent(id)}`, {
			reset: false
		});
	async function handleShowNew() {
		await view.loadEvents();
		await goto(page.url.pathname, { reset: false });
	}
	const handlePatch = (b: IssuePatch) => view.patch(b);
	async function handleDelete() {
		await view.remove();
		await goto(ws(slug, '/errors'));
	}
	const total24 = $derived(view.hist?.n.reduce((a, b) => a + b, 0) ?? 0);
</script>

<div class="space-y-6">
	{#if view.issue.error && !issue}
		<ErrorState scope="errors" error={view.issue.error} onretry={view.issue.refresh} />
	{:else if !issue}
		<div class="space-y-3" aria-busy="true">
			<div class="h-5 w-40 animate-pulse rounded-sm bg-track"></div>
			<div class="h-8 w-96 animate-pulse rounded-sm bg-track"></div>
			<div class="{card} h-20 animate-pulse"></div>
		</div>
	{:else}
		<IssueHeader
			{slug}
			{issue}
			projectName={view.project?.name}
			detail={view.detail}
			{canWrite}
			onpatch={handlePatch}
			ondelete={handleDelete}
		/>

		<div class="grid grid-cols-3 items-start gap-6">
			<div class="col-span-2 space-y-6">
				{#if view.eventsError}
					<ErrorState scope="errors" error={view.eventsError} onretry={() => view.loadEvents()} />
				{:else if view.events && !view.events.length}
					<div class="{card} p-5 text-sm text-text-secondary">{t('errors.pager.none')}</div>
				{:else if view.events && current}
					<div class="{card} px-5 py-3">
						<Pager
							events={view.events}
							{current}
							newCount={view.newEvents}
							onpick={pick}
							onshownew={handleShowNew}
						/>
					</div>
				{/if}
				{#if view.detailError}
					<ErrorState
						scope="errors"
						error={view.detailError}
						onretry={() => current && view.loadDetail(current)}
					/>
				{:else if view.detail}
					{#key view.detail.id}
						<StackTrace detail={view.detail} />
						<ContextPanel detail={view.detail} />
					{/key}
				{:else if view.events?.length}
					<div class="{card} h-64 animate-pulse"></div>
				{/if}
			</div>
			<div class="space-y-6">
				<section class="{card} p-5">
					<div class="mb-3 flex items-baseline justify-between">
						<h2 class="font-semibold">{t('errors.hist.title')}</h2>
						<span class="text-lg font-medium tabular-nums">{formatNumber(total24)}</span>
					</div>
					{#if view.hist}
						<Bars hist={view.hist} label={t('errors.hist.title')} />
					{:else}
						<div class="h-40 animate-pulse rounded-md bg-track"></div>
					{/if}
				</section>
				{#if view.events?.length}<TagDistribution events={view.events} />{/if}
				{#if view.detail}<Breadcrumbs items={view.detail.breadcrumbs ?? []} />{/if}
			</div>
		</div>
	{/if}
</div>
