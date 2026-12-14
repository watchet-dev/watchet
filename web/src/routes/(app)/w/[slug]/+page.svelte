<script lang="ts">
	// Workspace overview (Stage 1 A.11 dashboard frame + the tiles stages 2–5 register). Polled every 15 s.
	import { page } from '$app/state';
	import { all, api, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Channel } from '#lib/api/types/notifications.js';
	import type { Summary } from '#lib/api/types/overview.js';
	import Activity from '#lib/components/overview/Activity.svelte';
	import BackupsCard from '#lib/components/overview/BackupsCard.svelte';
	import Checklist from '#lib/components/overview/Checklist.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import ErrorsCard from '#lib/components/overview/ErrorsCard.svelte';
	import { formatLongDay } from '#lib/utils/time.js';
	import LimitsCard from '#lib/components/overview/LimitsCard.svelte';
	import Notices from '#lib/components/overview/Notices.svelte';
	import OverviewSkeleton from '#lib/components/overview/OverviewSkeleton.svelte';
	import ServersCard from '#lib/components/overview/ServersCard.svelte';
	import SitesCard from '#lib/components/overview/SitesCard.svelte';
	import StatusHero from '#lib/components/overview/StatusHero.svelte';
	import { greetingKey, isEmptyWorkspace } from '#lib/components/overview/summary.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';

	const slug = $derived(page.params.slug ?? '');
	const workspace = $derived(
		auth.me?.memberships.find((m) => m.workspace.slug === slug)?.workspace.name ?? slug
	);

	const summary = $derived.by(() => {
		const s = slug;
		return poll((signal) => api.get<Summary>(ws(s, '/dashboard/summary'), { signal }), 15_000);
	});
	const channels = $derived.by(() => {
		const s = slug;
		return poll(() => all<Channel>(ws(s, '/channels')), 30_000);
	});
	$effect(() => summary.start());
	$effect(() => channels.start());

	const channelNames = $derived(new Map((channels.data ?? []).map((c) => [c.id, c.name])));

	// Durations of open problems tick every second.
	let now = $state(Date.now());
	$effect(() => {
		const id = setInterval(() => (now = Date.now()), 1000);
		return () => clearInterval(id);
	});
</script>

<div class="mx-auto max-w-[90rem]">
	<header class="mb-6">
		<h1 class="text-[1.75rem] leading-9 font-semibold tracking-[-0.02em]">
			{t(`overview.greeting.${greetingKey(new Date(now).getHours())}`)}
		</h1>
		<p class="mt-1 text-sm text-text-tertiary">{formatLongDay(now)} · {workspace}</p>
	</header>

	{#if summary.data}
		{@const s = summary.data}
		{#if summary.error}
			<ErrorState error={summary.error} onretry={summary.refresh} class="mb-6" />
		{/if}
		<div class="grid grid-cols-[minmax(0,1fr)_21.25rem] items-start gap-6">
			<div class="space-y-6">
				{#if s.notices.length}<Notices notices={s.notices} {slug} />{/if}
				{#if isEmptyWorkspace(s)}
					<Checklist
						summary={s}
						hasChannel={channelNames.size > 0}
						{slug}
						canWrite={auth.isDeveloper(slug)}
					/>
				{/if}
				<StatusHero summary={s} {now} />
				<Activity summary={s} channels={channelNames} {slug} {now} />
			</div>
			<aside class="space-y-6">
				{#if s.sites}<SitesCard sites={s.sites} ssl={s.ssl} {slug} />{/if}
				{#if s.servers}<ServersCard servers={s.servers} {slug} />{/if}
				{#if s.errors}<ErrorsCard errors={s.errors} {slug} />{/if}
				{#if s.backups}<BackupsCard backups={s.backups} {slug} />{/if}
				{#key slug}
					<LimitsCard
						{slug}
						limits={s.workspace.limits}
						known={{
							sites: s.sites?.total,
							servers: s.servers?.total,
							channels: channels.data?.length
						}}
					/>
				{/key}
			</aside>
		</div>
	{:else if summary.error}
		<ErrorState error={summary.error} onretry={summary.refresh} />
	{:else}
		<OverviewSkeleton />
	{/if}
</div>
