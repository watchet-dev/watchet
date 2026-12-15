<script lang="ts">
	// Issue page (spec 4.11, "/errors/issues/[id]"): header with actions, histogram, event pager with
	// `?event=` in the URL and the list of stored events, stack trace, breadcrumbs, context, tags and
	// their distribution.
	import { untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import type { PageProps } from './$types';
	import { ws } from '#lib/api/http.js';
	import type { IssuePatch } from '#lib/api/types/errors.js';
	import Breadcrumbs from '#lib/components/errors/Breadcrumbs.svelte';
	import ContextPanel from '#lib/components/errors/ContextPanel.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import EventList from '#lib/components/errors/EventList.svelte';
	import HistCard from '#lib/components/errors/HistCard.svelte';
	import type { HistPeriod } from '#lib/components/errors/hist.js';
	import IssueHeader from '#lib/components/errors/IssueHeader.svelte';
	import { IssueView } from '#lib/components/errors/issueView.svelte.js';
	import Pager from '#lib/components/errors/Pager.svelte';
	import StackTrace from '#lib/components/errors/StackTrace.svelte';
	import TagDistribution from '#lib/components/errors/TagDistribution.svelte';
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
						<EventList events={view.events} {current} onpick={pick} />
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
				<HistCard
					hist={view.hist}
					period={view.period}
					onperiod={(p: HistPeriod) => view.setPeriod(p)}
				/>
				{#if view.events?.length}<TagDistribution events={view.events} />{/if}
				{#if view.detail}<Breadcrumbs items={view.detail.breadcrumbs ?? []} />{/if}
			</div>
		</div>
	{/if}
</div>
