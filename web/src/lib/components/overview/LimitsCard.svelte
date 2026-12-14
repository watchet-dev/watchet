<script lang="ts">
	// Workspace limits on the overview: what the workspace uses of each quota the hub admin set
	// (`workspace.limits` of the summary). Sites, servers and channels come with the page; standalone
	// certificates, error projects and backup storage are read here, only for the limits that exist.
	import { untrack } from 'svelte';
	import { all, api, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Storage } from '#lib/api/types/backups.js';
	import type { Project } from '#lib/api/types/errors.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import Meter from '#lib/components/common/Meter.svelte';
	import { listSsl } from '#lib/components/sites/api.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatBytes } from '#lib/utils/bytes.js';
	import { formatNumber } from '#lib/utils/format.js';
	import { quotaRows, type QuotaRow } from './limits.js';

	type Props = {
		slug: string;
		limits: Record<string, number>;
		/** Usage the page already has: sites, servers, channels. */
		known: Partial<Record<string, number | null>>;
	};
	let { slug, limits, known }: Props = $props();

	const extra = poll(async (signal) => {
		const has = untrack(() => limits);
		const out: Record<string, number> = {};
		await Promise.all([
			'ssl_targets' in has &&
				listSsl(slug, signal).then(
					(l) => (out.ssl_targets = l.filter((x) => !x.auto_created).length)
				),
			'error_projects' in has &&
				all<Project>(ws(slug, '/errors/projects')).then((l) => (out.error_projects = l.length)),
			'backup_gb' in has &&
				api
					.get<Storage>(ws(slug, '/backups/storage'), { signal })
					.then((s) => (out.backup_gb = s.used_bytes))
		]);
		return out;
	}, 60_000);
	$effect(() => extra.start());

	const rows = $derived(quotaRows(limits, { ...known, ...extra.data }));
	const amount = (r: QuotaRow, n: number) => (r.bytes ? formatBytes(n) : formatNumber(n));
</script>

{#if rows.length}
	<section class="rounded-xl border border-border-subtle bg-surface p-5">
		<h2 class="text-[0.9375rem] leading-6 font-semibold">{t('overview.limits.title')}</h2>
		<p class="mt-0.5 text-[0.8125rem] leading-5 text-text-tertiary">{t('overview.limits.text')}</p>
		{#if extra.error && !extra.data}
			<ErrorState compact error={extra.error} onretry={extra.refresh} class="mt-4" />
		{/if}
		<div class="mt-4 space-y-3">
			{#each rows as r (r.key)}
				<Meter
					label={t(`common.quota.${r.key}`)}
					value={r.pct}
					detail={r.used == null
						? '—'
						: t('overview.limits.of', { used: amount(r, r.used), limit: amount(r, r.limit) })}
				/>
			{/each}
		</div>
	</section>
{/if}
