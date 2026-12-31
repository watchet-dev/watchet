<script lang="ts">
	// /w/[slug]/reports (S21-UI-3): uptime of sites over whole days, its CSV, and reports sent by schedule. A link
	// from a sent report brings its days and its schedule, whose sites and time zone the report then takes.
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import Download from '@lucide/svelte/icons/download';
	import Send from '@lucide/svelte/icons/send';
	import { API } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { ReportSchedule, SlaReport } from '#lib/api/types/reports.js';
	import ConfirmDialog from '#lib/components/common/ConfirmDialog.svelte';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import PageHeader from '#lib/components/common/PageHeader.svelte';
	import { requestIds } from '#lib/components/common/requestIds.js';
	import { toast } from '#lib/components/common/toast.js';
	import { reportActions, slaPath } from '#lib/components/reports/api.js';
	import { scopeErrors, scopeFromLink, scopeOf, scopeQuery } from '#lib/components/reports/form.js';
	import { ReportOptions } from '#lib/components/reports/options.svelte.js';
	import { daysOf, today, validDays, zoneOr } from '#lib/components/reports/period.js';
	import ReportPicker from '#lib/components/reports/ReportPicker.svelte';
	import SchedulesCard from '#lib/components/reports/SchedulesCard.svelte';
	import SendSheet from '#lib/components/reports/SendSheet.svelte';
	import ScheduleSheet from '#lib/components/reports/ScheduleSheet.svelte';
	import SlaTable from '#lib/components/reports/SlaTable.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { userTz } from '#lib/utils/time.js';

	const slug = $derived(page.params.slug ?? '');
	const canWrite = $derived(auth.can(slug, 'status.manage'));
	const act = $derived(reportActions(slug));
	const own = userTz() || Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';

	const options = $derived(new ReportOptions(slug));
	$effect(() => void options.load());
	const schedules = poll((signal) => act.schedules(signal), 60_000);
	$effect(() => schedules.start());

	const asked = page.url.searchParams;
	const linked = asked.get('schedule');
	let zone = $state(zoneOr(asked.get('time_zone'), own));
	let scope = $state(scopeFromLink(asked));
	let days = $state({
		...daysOf('last_month', today(own)),
		...(asked.get('from') && asked.get('to')
			? { from: asked.get('from') ?? '', to: asked.get('to') ?? '' }
			: {})
	});
	// The report waits for the schedule of a link, so it does not first show other sites.
	let ready = $state(!linked);
	let gone = $state(false);
	$effect(() => {
		if (ready || !schedules.data) return;
		const s = schedules.data.items.find((x) => x.id === linked);
		untrack(() => {
			gone = !s;
			scope = scopeOf(s);
			zone = s?.time_zone ?? own;
			ready = true;
		});
	});

	const query = $derived(
		ready && validDays(days) && !Object.keys(scopeErrors(scope)).length
			? { ...days, time_zone: zone, ...scopeQuery(scope) }
			: null
	);
	let report = $state.raw<SlaReport | null>(null);
	/** The query `report` answers: under newer choices its figures are the old ones. */
	let answered = $state.raw<unknown>(null);
	const stale = $derived(!!report && answered !== query);
	let failure = $state.raw<unknown>(null);
	let tries = $state(0);
	$effect(() => {
		void tries;
		const asked = query;
		if (!asked) return;
		const ctrl = new AbortController();
		act.sla(asked, ctrl.signal).then(
			(r) => {
				report = r;
				answered = asked;
				failure = null;
			},
			(e: unknown) => {
				if (!ctrl.signal.aborted) failure = e;
			}
		);
		return () => ctrl.abort();
	});

	let onceOpen = $state(false);
	let formOpen = $state(false);
	let edited = $state.raw<ReportSchedule | null>(null);
	let deleting = $state.raw<ReportSchedule | null>(null);
	let sending = $state.raw<ReportSchedule | null>(null);
	let ridOf = requestIds();

	function handleForm(s: ReportSchedule | null) {
		edited = s;
		formOpen = true;
	}
	function handleSaved(wasEdit: boolean) {
		toast.success(t(wasEdit ? 'reports.toast.saved' : 'reports.toast.created'));
		void schedules.refresh();
	}
	function handleSend(s: ReportSchedule) {
		ridOf = requestIds();
		sending = s;
	}
	async function handleSent() {
		if (!sending) return;
		await act.send(sending.id, ridOf(sending.id));
		toast.success(t('reports.toast.sent'));
	}
	async function handleDelete() {
		if (!deleting) return;
		await act.remove(deleting.id);
		toast.success(t('reports.toast.deleted'));
		void schedules.refresh();
	}
</script>

{#snippet actions()}
	{#if query && report?.sites.length}
		<Button variant="outline" href="{API}{slaPath(slug, query, '.csv')}" download>
			<Download />{t('reports.csv')}
		</Button>
		{#if canWrite}
			<Button onclick={() => (onceOpen = true)}><Send />{t('reports.schedule.send')}</Button>
		{/if}
	{/if}
{/snippet}

<PageHeader title={t('nav.reports')} subtitle={t('reports.subtitle')} {actions} />

<div class="flex flex-col gap-5">
	<ReportPicker bind:scope bind:days now={today(zone)} {options} />
	{#if options.error}<ErrorState error={options.error} onretry={options.load} />{/if}
	{#if gone}<p class="text-sm text-text-secondary">{t('reports.link.gone')}</p>{/if}
	{#if failure}
		<ErrorState error={failure} scope="reports" onretry={() => (tries += 1)} />
	{:else if (ready && !query) || (!ready && schedules.error)}
		<!-- The picker or the error below says what is wrong; other figures would look like the answer. -->
	{:else if !report}
		<Skeleton class="h-24 rounded-xl" />
		<Skeleton class="h-56 rounded-xl" />
	{:else if report.sites.length}
		<div class={['flex flex-col gap-3', stale && 'opacity-60']} aria-busy={stale}>
			<SlaTable {report} />
			<p class="text-xs text-text-tertiary">{t('reports.note', { zone: report.time_zone })}</p>
		</div>
	{:else}
		<EmptyState title={t('reports.empty.title')} text={t('reports.empty.text')} />
	{/if}
	{#if schedules.error && !schedules.data}
		<ErrorState error={schedules.error} onretry={schedules.refresh} />
	{:else if schedules.data}
		<SchedulesCard
			items={schedules.data.items}
			{options}
			{canWrite}
			onadd={() => handleForm(null)}
			onedit={handleForm}
			onsend={handleSend}
			ondelete={(s: ReportSchedule) => (deleting = s)}
		/>
	{/if}
</div>

{#if canWrite}
	{#if query}
		<SendSheet
			bind:open={onceOpen}
			{slug}
			{query}
			count={report?.sites.length ?? 0}
			{options}
			onsent={() => toast.success(t('reports.toast.sent'))}
		/>
	{/if}
	<ScheduleSheet
		bind:open={formOpen}
		{slug}
		zone={own}
		schedule={edited}
		{options}
		onsaved={handleSaved}
	/>
	<ConfirmDialog
		scope="reports"
		bind:open={() => sending != null, (v) => (sending = v ? sending : null)}
		title={t('reports.send.title')}
		description={t('reports.send.text')}
		confirmLabel={t('reports.schedule.send')}
		tone="primary"
		onconfirm={handleSent}
	/>
	<ConfirmDialog
		scope="reports"
		bind:open={() => deleting != null, (v) => (deleting = v ? deleting : null)}
		title={t('reports.delete.title')}
		description={t('reports.delete.text')}
		confirmLabel={t('common.delete')}
		onconfirm={handleDelete}
	/>
{/if}
