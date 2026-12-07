<script lang="ts">
	// /w/[slug]/servers: stat tiles, filter row and the server list (stage-3 spec §7). The list is
	// polled every 30 s, live values every 15 s, CPU sparklines every 60 s (minute averages).
	import Plus from '@lucide/svelte/icons/plus';
	import Search from '@lucide/svelte/icons/search';
	import ServerIcon from '@lucide/svelte/icons/server';
	import { all, api, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { AlertRule, Live, Server, Sparklines } from '#lib/api/types/servers.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import AddServerDialog from './AddServerDialog.svelte';
	import EmptyState from './EmptyState.svelte';
	import ErrorCallout from './ErrorCallout.svelte';
	import ServerRow from './ServerRow.svelte';
	import ServersSummary from './ServersSummary.svelte';
	import { effectiveRules, limit, needsAttention, sortServers, summarize } from './metrics.js';
	import { btn, card, input, rowGrid } from './ui.js';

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
	const canWrite = $derived(auth.role(slug) === 'developer');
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
	const seg = (on: boolean) =>
		`flex h-6 items-center gap-1.5 rounded-sm px-2.5 text-[13px] font-medium ${on ? 'bg-surface-selected text-text-primary' : 'text-text-secondary hover:text-text-primary'}`;
</script>

<div class="mx-auto max-w-[1440px] space-y-6">
	<header class="flex items-start justify-between gap-4">
		<div>
			<h1 class="text-2xl font-semibold">{t('servers.title')}</h1>
			{#if servers.data}
				<p class="mt-1 text-[13px] text-text-secondary">
					{tn('servers.subtitle', list.length)}
				</p>
			{/if}
		</div>
		{#if canWrite}
			<button class={btn.accent} onclick={() => (adding = true)}>
				<Plus class="size-4" />{t('servers.add.button')}
			</button>
		{/if}
	</header>

	{#if servers.error && !servers.data}
		<ErrorCallout error={servers.error} onretry={servers.refresh} />
	{:else if servers.loading && !servers.data}
		<div class="grid grid-cols-4 gap-4">
			{#each [1, 2, 3, 4] as i (i)}<div
					class="h-[102px] animate-pulse rounded-xl bg-fill-hover"
				></div>{/each}
		</div>
		<div class="h-64 animate-pulse rounded-xl bg-fill-hover"></div>
	{:else if list.length === 0}
		<div class={card}>
			<EmptyState icon={ServerIcon} title={t('servers.empty.title')} text={t('servers.empty.text')}>
				{#snippet action()}
					{#if canWrite}
						<button class={btn.accent} onclick={() => (adding = true)}>
							<Plus class="size-4" />{t('servers.add.button')}
						</button>
					{/if}
				{/snippet}
			</EmptyState>
		</div>
	{:else}
		<ServersSummary s={summarize(list, liveMap)} diskLimit={limit(effOf(''), 'disk')} />
		{#if live.error}<ErrorCallout error={live.error} onretry={live.refresh} />{/if}
		<div class="flex items-center gap-3">
			<div class="relative w-60">
				<Search class="absolute top-2 left-2.5 size-4 text-text-muted" />
				<input class="{input} pl-8" bind:value={q} placeholder={t('servers.filter')} />
			</div>
			<div class="flex h-8 items-center gap-0.5 rounded-sm border border-border-default p-0.5">
				<button class={seg(!onlyAttention)} onclick={() => (onlyAttention = false)}>
					{t('servers.seg.all')}<span class="text-text-tertiary tabular-nums">{list.length}</span>
				</button>
				<button class={seg(onlyAttention)} onclick={() => (onlyAttention = true)}>
					{t('servers.seg.attention')}<span
						class="tabular-nums {flagged ? 'text-warning' : 'text-text-tertiary'}"
					>
						{flagged}
					</span>
				</button>
			</div>
			<span class="ml-auto text-[13px] text-text-tertiary">{t('servers.sorted')}</span>
		</div>
		<div class="{card} overflow-hidden">
			<div
				class="grid {rowGrid} border-l-2 border-l-transparent px-4 py-2.5 text-[13px] text-text-tertiary"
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
			{#each shown as s (s.id)}
				<ServerRow
					server={s}
					live={liveMap[s.id]}
					spark={sparks.data?.[s.id]?.cpu ?? []}
					eff={effOf(s.id)}
					{slug}
				/>
			{:else}
				<div
					class="border-t border-border-subtle px-4 py-10 text-center text-[13px] text-text-tertiary"
				>
					{t('servers.no_match')}
				</div>
			{/each}
		</div>
	{/if}
</div>

{#if canWrite}<AddServerDialog bind:open={adding} {slug} oncreated={servers.refresh} />{/if}
