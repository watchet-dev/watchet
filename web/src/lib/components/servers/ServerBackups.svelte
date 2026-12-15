<script lang="ts">
	// Backups card of the server page (stage-5-backups.md §8): restic version, databases backed up,
	// whether the repository password was confirmed as saved, and a link to the server's backups.
	// Hidden when the hub has no backups module (404).
	import ArrowRight from '@lucide/svelte/icons/arrow-right';
	import { all, api, ApiError, ws, type Page } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Repo, Source } from '#lib/api/types/backups.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { formatDate } from '#lib/utils/time.js';
	import ChartPanel from './ChartPanel.svelte';

	type Props = { slug: string; id: string };
	let { slug, id }: Props = $props();

	const res = poll(async (signal) => {
		const [repos, sources] = await Promise.all([
			api.get<Page<Repo>>(ws(slug, '/backups/repos'), { query: { server: id }, signal }),
			all<Source>(ws(slug, '/backups/sources'), { server: id })
		]);
		const repo = repos.items.find((r) => r.archived_ms == null) ?? repos.items[0] ?? null;
		return { repo, sources: sources.filter((s) => s.present) };
	}, 60_000);
	$effect(() => res.start());
	const absent = $derived(res.error instanceof ApiError && res.error.status === 404);
	const href = $derived(
		ws(slug, '/backups') + (res.data?.repo ? `?repo=${encodeURIComponent(res.data.repo.id)}` : '')
	);
</script>

{#snippet fact(name: string, value: string, warn = false)}
	<div class="flex items-baseline justify-between gap-3 text-sm">
		<dt class="text-text-tertiary">{name}</dt>
		<dd class={['text-right tabular-nums', warn && 'text-warning']}>{value}</dd>
	</div>
{/snippet}

{#if !absent}
	<ChartPanel title={t('nav.backups')}>
		{#if res.error && !res.data}
			<ErrorState compact scope="backups" error={res.error} onretry={res.refresh} />
		{:else if res.data}
			{@const { repo, sources } = res.data}
			{#if !repo && sources.length === 0}
				<p class="text-sm text-text-tertiary">{t('servers.backups.none')}</p>
			{:else}
				<dl class="space-y-2">
					{@render fact(t('servers.backups.sources'), tn('servers.backups.count', sources.length))}
					{@render fact(t('backups.repo.restic'), repo?.restic_version || '—')}
					{@render fact(
						t('servers.backups.password'),
						repo?.password_confirmed_ms
							? t('servers.backups.confirmed', { date: formatDate(repo.password_confirmed_ms) })
							: t('backups.repo.password_short'),
						!repo?.password_confirmed_ms
					)}
				</dl>
			{/if}
			<div class="mt-2 flex justify-end">
				<Button variant="ghost" class="-mr-2 text-text-secondary" {href}>
					{t('servers.backups.open')}<ArrowRight />
				</Button>
			</div>
		{/if}
	</ChartPanel>
{/if}
