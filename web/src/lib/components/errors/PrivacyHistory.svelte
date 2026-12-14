<script lang="ts">
	// Privacy change history of the project (spec 4.5): who changed which privacy setting, from what to
	// what, read from the workspace audit log. Reloads when the project is saved (`updated`).
	import { untrack } from 'svelte';
	import { api, ws, type Page } from '#lib/api/http.js';
	import type { AuditEntry } from '#lib/api/types/core.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import Skeleton from '#lib/components/common/Skeleton.svelte';
	import TimeAgo from '#lib/components/common/TimeAgo.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { card } from '#lib/components/common/styles.js';
	import { PRIVACY_LABELS, collectPrivacy, type PrivacyRow } from './privacy.js';

	type Props = { slug: string; projectId: string; updated: number };
	let { slug, projectId, updated }: Props = $props();

	let rows = $state<PrivacyRow[]>([]);
	let cursor = $state<string | null>(null);
	let loading = $state(true);
	let more = $state(false);
	let error = $state<unknown>(null);

	const fetchPage = (c: string | null) =>
		api.get<Page<AuditEntry>>(ws(slug, '/audit'), {
			query: { action: 'error_project.update', limit: 200, cursor: c }
		});

	async function load(from: string | null) {
		if (from) more = true;
		else loading = true;
		error = null;
		try {
			const r = await collectPrivacy(fetchPage, projectId, from, 10);
			rows = from ? [...rows, ...r.rows] : r.rows;
			cursor = r.cursor;
		} catch (e) {
			error = e;
		} finally {
			loading = more = false;
		}
	}
	$effect(() => {
		void [slug, projectId, updated];
		untrack(() => void load(null));
	});

	const value = (v: string | boolean) =>
		typeof v === 'boolean'
			? t(v ? 'errors.history.on' : 'errors.history.off')
			: t(`errors.privacy.ip.${v}`);
	const actor = (a: PrivacyRow['actor']) =>
		a.kind === 'cli'
			? t('settings.audit.actor_cli')
			: a.kind === 'system'
				? t('settings.audit.actor_system')
				: (a.name ?? a.email ?? '—');
</script>

<section class="{card} p-5">
	<h2 class="font-semibold">{t('errors.history.title')}</h2>
	<p class="mb-4 text-xs text-text-tertiary">{t('errors.history.text')}</p>
	{#if loading}
		<Skeleton rows={3} height={36} />
	{:else if error && !rows.length}
		<ErrorState scope="errors" {error} onretry={() => void load(null)} />
	{:else if !rows.length}
		<p class="text-sm text-text-secondary">
			{t(cursor ? 'errors.history.none_recent' : 'errors.history.none')}
		</p>
	{:else}
		<ul class="divide-y divide-border-subtle text-sm">
			{#each rows as r (r.id)}
				<li class="flex items-start gap-4 py-2.5 first:pt-0">
					<div class="w-40 shrink-0">
						<div class="truncate">{actor(r.actor)}</div>
						<TimeAgo ms={r.ts_ms} style="short" class="text-xs text-text-tertiary" />
					</div>
					<ul class="min-w-0 flex-1 space-y-0.5">
						{#each r.changes as c (c.field)}
							<li>
								<span class="text-text-secondary">{t(PRIVACY_LABELS[c.field])}:</span>
								{value(c.from)} → <span class="font-medium">{value(c.to)}</span>
							</li>
						{/each}
					</ul>
				</li>
			{/each}
		</ul>
	{/if}
	{#if !loading && (error ? rows.length : cursor)}
		<div class="mt-3 flex items-center gap-3">
			{#if error}
				<ErrorState scope="errors" compact {error} onretry={() => void load(cursor)} />
			{:else}
				<Button variant="outline" size="sm" loading={more} onclick={() => void load(cursor)}>
					{t('errors.history.more')}
				</Button>
			{/if}
		</div>
	{/if}
</section>
