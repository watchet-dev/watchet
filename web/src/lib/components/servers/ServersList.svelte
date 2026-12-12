<script lang="ts">
	// /w/[slug]/servers: stat tiles, filter row and the server list (stage-3 spec §7). The list is
	// polled every 30 s, live values every 15 s, CPU sparklines every 60 s (minute averages).
	import Pager from '#lib/components/common/Pager.svelte';
	import Plus from '@lucide/svelte/icons/plus';
	import Search from '@lucide/svelte/icons/search';
	import ServerIcon from '@lucide/svelte/icons/server';
	import { all, api, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { AlertRule, Live, Server, Sparklines } from '#lib/api/types/servers.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import PageHeader from '#lib/components/common/PageHeader.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import AddServerDialog from './AddServerDialog.svelte';
	import ServerRow, { rowGrid } from './ServerRow.svelte';
	import ServersSummary from './ServersSummary.svelte';
	import { effectiveRules, limit, needsAttention, sortServers, summarize } from './metrics.js';

	type Props = { slug: string };
	let { slug }: Props = $props();

	const servers = poll(() => all<Server>(ws(slug, '/servers')), 30_000);
	const live = poll((signal) => api.get<Live>(ws(slug, '/servers/live'), { signal }), 15_000);
	const rules = poll(() => all<AlertRule>(ws(slug, '/alert-rules')), 300_000);
	const ids = $derived((servers.data ?? []).map((s) => s.id).join(','));
	const sparks = poll(async (signal) => {
		const list = ids ? ids.split(',') : [];
		const out: Sparklines = {};
		for (let i = 0; i < list.length; i += 100) {
			const ids = list.slice(i, i + 100).join(',');
			Object.assign(
				out,
				await api.get<Sparklines>(ws(slug, '/servers/sparklines'), { query: { ids }, signal })
			);
		}
		return out;
	}, 60_000);

	$effect(() => servers.start());
	$effect(() => live.start());
	$effect(() => rules.start());
	$effect(() => {
		void ids;
		return sparks.start();
	});

	let q = $state('');
	let onlyAttention = $state(false);
	let adding = $state(false);
	const canWrite = $derived(auth.can(slug, 'servers.manage'));
	const liveMap = $derived(live.data?.servers ?? {});
	const effOf = (id: string) => (rules.data ? effectiveRules(rules.data, id) : null);
	const attention = (s: Server) => needsAttention(liveMap[s.id], effOf(s.id));
	const list = $derived(servers.data ?? []);
	const flagged = $derived(list.filter(attention).length);
	const shown = $derived(
		sortServers(
			list.filter((s) => {
				const needle = q.trim().toLowerCase();
				const hit =
					!needle ||
					s.name.toLowerCase().includes(needle) ||
					(s.host_info?.hostname ?? '').toLowerCase().includes(needle);
				return hit && (!onlyAttention || attention(s));
			}),
			liveMap,
			attention
		)
	);
</script>

<div class="mx-auto max-w-[90rem] space-y-6">
	<PageHeader
		title={t('servers.title')}
		subtitle={servers.data ? tn('servers.subtitle', list.length) : undefined}
	>
		{#snippet actions()}
			{#if canWrite}
				<Button onclick={() => (adding = true)}><Plus />{t('servers.add.button')}</Button>
			{/if}
		{/snippet}
	</PageHeader>

	{#if servers.error && !servers.data}
		<ErrorState error={servers.error} onretry={servers.refresh} />
	{:else if servers.loading && !servers.data}
		<div class="grid grid-cols-4 gap-4">
			{#each [1, 2, 3, 4] as i (i)}<Skeleton class="h-[6.375rem] rounded-xl" />{/each}
		</div>
		<Skeleton class="h-64 rounded-xl" />
	{:else if list.length === 0}
		<Card.Root>
			<EmptyState icon={ServerIcon} title={t('servers.empty.title')} text={t('servers.empty.text')}>
				{#snippet actions()}
					{#if canWrite}
						<Button onclick={() => (adding = true)}><Plus />{t('servers.add.button')}</Button>
					{/if}
				{/snippet}
			</EmptyState>
		</Card.Root>
	{:else}
		<ServersSummary s={summarize(list, liveMap)} diskLimit={limit(effOf(''), 'disk')} />
		{#if live.error}<ErrorState error={live.error} onretry={live.refresh} />{/if}
		<div class="flex items-center gap-3">
			<div class="relative w-60">
				<Search class="absolute top-2 left-2.5 size-4 text-text-muted" />
				<Input
					class="pl-8"
					bind:value={q}
					placeholder={t('servers.filter')}
					aria-label={t('servers.filter')}
				/>
			</div>
			<ToggleGroup.Root
				type="single"
				variant="outline"
				size="sm"
				bind:value={
					() => (onlyAttention ? 'attention' : 'all'),
					(v) => {
						if (v) onlyAttention = v === 'attention';
					}
				}
			>
				<ToggleGroup.Item value="all">
					{t('servers.seg.all')}<span class="text-text-tertiary tabular-nums">{list.length}</span>
				</ToggleGroup.Item>
				<ToggleGroup.Item value="attention">
					{t('servers.seg.attention')}<span
						class="tabular-nums {flagged ? 'text-warning' : 'text-text-tertiary'}"
					>
						{flagged}
					</span>
				</ToggleGroup.Item>
			</ToggleGroup.Root>
			<span class="ml-auto text-[0.8125rem] text-text-tertiary">{t('servers.sorted')}</span>
		</div>
		<Card.Root class="gap-0 py-0">
			<div
				class="grid {rowGrid} border-l-2 border-l-transparent px-4 py-2.5 text-[0.8125rem] whitespace-nowrap text-text-tertiary"
			>
				<span></span><span>{t('servers.col.server')}</span><span>{t('servers.col.cpu')}</span>
				<span>{t('servers.col.memory')}</span><span>{t('servers.col.disk')}</span>
				<span class="text-right">{t('servers.col.load')}</span><span>
					{t('servers.col.cpu_1h')}
				</span>
				<span class="text-right">{t('servers.col.up')}</span><span class="text-right">
					{t('servers.col.agent')}
				</span>
			</div>
			<Pager items={shown}>
				{#snippet children(pageItems: typeof shown)}
					{#each pageItems as s (s.id)}
						<ServerRow
							server={s}
							live={liveMap[s.id]}
							spark={sparks.data?.[s.id]?.cpu ?? []}
							eff={effOf(s.id)}
							{slug}
						/>
					{:else}
						<div
							class="border-t border-border-subtle px-4 py-10 text-center text-[0.8125rem] text-text-tertiary"
						>
							{t('servers.no_match')}
						</div>
					{/each}
				{/snippet}
			</Pager>
		</Card.Root>
	{/if}
</div>

{#if canWrite}<AddServerDialog bind:open={adding} {slug} oncreated={servers.refresh} />{/if}
