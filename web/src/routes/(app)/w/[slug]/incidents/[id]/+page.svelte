<script lang="ts">
	// One incident (stage-1 `GET /incidents/{id}`), polled every 15 s: state and severity, the reason,
	// its facts and the rule that opened it, a link to its notification history; a developer
	// acknowledges it while it is open.
	import { page } from '$app/state';
	import { api, ApiError, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Incident, Rule } from '#lib/api/types/notifications.js';
	import AckButton from '#lib/components/common/AckButton.svelte';
	import BackLink from '#lib/components/common/BackLink.svelte';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import { card } from '#lib/components/common/styles.js';
	import IncidentFacts from '#lib/components/incidents/IncidentFacts.svelte';
	import { kindLabel } from '#lib/components/notifications/kinds.js';
	import { severityTone } from '#lib/components/overview/summary.js';
	import { reasonText } from '#lib/components/sites/conditions.js';
	import IncidentMessages from '#lib/components/status/IncidentMessages.svelte';
	import { onStatusPages } from '#lib/components/status/public.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';

	const slug = $derived(page.params.slug ?? '');
	const id = $derived(page.params.id ?? '');
	const canAck = $derived(auth.isDeveloper(slug));

	const res = poll(
		(signal) => api.get<Incident>(ws(slug, `/incidents/${encodeURIComponent(id)}`), { signal }),
		15_000
	);
	$effect(() => res.start());
	const x = $derived(res.data?.id === id ? res.data : undefined);
	const notFound = $derived(res.error instanceof ApiError && res.error.status === 404);

	// The rule is read once per rule id; a deleted rule leaves the field empty.
	const ruleId = $derived(x?.rule_id ?? null);
	const rule = $derived.by(() => {
		const rid = ruleId;
		return rid
			? poll((signal) => api.get<Rule>(ws(slug, `/alert-rules/${rid}`), { signal }))
			: null;
	});
	$effect(() => rule?.start());

	let now = $state(Date.now());
	$effect(() => {
		const timer = setInterval(() => (now = Date.now()), 30_000);
		return () => clearInterval(timer);
	});
</script>

<svelte:head>
	<title>{x ? `${kindLabel(x.kind)} · ${x.source_name}` : t('nav.incidents')} · Watchet</title>
</svelte:head>

<div class="mx-auto max-w-[75rem]">
	{#if !x}
		<div class="mb-6"><BackLink href={ws(slug, '/incidents')} /></div>
		{#if notFound}
			<Card.Root><EmptyState title={t('incidents.detail.not_found')} /></Card.Root>
		{:else if res.error}
			<ErrorState error={res.error} onretry={res.refresh} />
		{:else}
			<Skeleton class="mb-6 h-14 w-1/2" />
			<Skeleton class="h-48 rounded-xl" />
		{/if}
	{:else}
		<header class="mb-6 flex flex-wrap items-start gap-4">
			<div class="min-w-48 flex-1">
				<div class="flex items-center gap-3">
					<BackLink href={ws(slug, '/incidents')} />
					<h1 class="-ml-1 truncate text-2xl leading-8 font-semibold tracking-[-0.02em]">
						{kindLabel(x.kind)}
					</h1>
					{#if x.state === 'open'}
						<StatusBadge tone={severityTone(x.severity)}>{t('incidents.state.open')}</StatusBadge>
					{:else}
						<StatusBadge tone="ok">{t('incidents.state.resolved')}</StatusBadge>
					{/if}
				</div>
				<p class="mt-1 text-xs text-text-tertiary">{x.source_name}</p>
			</div>
			<div class="ml-auto flex flex-wrap items-center justify-end gap-2">
				<Button
					variant="outline"
					href={ws(slug, `/notifications?tab=history&incident=${encodeURIComponent(x.id)}`)}
				>
					{t('incidents.detail.deliveries')}
				</Button>
				{#if canAck && x.state === 'open' && !x.acked && !x.point}
					<AckButton {slug} id={x.id} onacked={res.refresh} />
				{/if}
			</div>
		</header>

		{#if res.error}<ErrorState error={res.error} onretry={res.refresh} class="mb-5" />{/if}
		<section class="{card} p-5">
			<h2 class="text-xs text-text-tertiary">{t('incidents.col.reason')}</h2>
			<p class="mt-0.5 mb-5 text-sm break-words">{reasonText(x.last_reason || x.cause) || '—'}</p>
			{#if x.cause && x.last_reason && x.cause !== x.last_reason}
				<h2 class="text-xs text-text-tertiary">{t('incidents.detail.cause')}</h2>
				<p class="mt-0.5 mb-5 text-sm break-words text-text-secondary">{reasonText(x.cause)}</p>
			{/if}
			<IncidentFacts {slug} {x} rule={rule?.data} {now} />
		</section>
		{#if onStatusPages(x.kind)}
			{#key x.id}
				<IncidentMessages {slug} incident={x.id} canWrite={auth.can(slug, 'status.manage')} />
			{/key}
		{/if}
	{/if}
</div>
