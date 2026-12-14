<script lang="ts">
	// Audit log of a workspace (route 34), or the hub-wide log without `slug` (admins: hub actions and
	// workspace metadata, filterable by workspace): newest first, 50 per page, filter by action prefix.
	import ScrollText from '@lucide/svelte/icons/scroll-text';
	import { all, api, type Page } from '#lib/api/http.js';
	import type { Workspace } from '#lib/api/types/admin.js';
	import type { AuditEntry } from '#lib/api/types/settings.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import SelectInput from '#lib/components/common/SelectInput.svelte';
	import Skeleton from '#lib/components/common/Skeleton.svelte';
	import { toast } from '#lib/components/common/toast.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import AuditTable from './AuditTable.svelte';
	import { ACTION_PREFIXES, HUB_ACTION_PREFIXES, auditQuery } from './audit.js';

	type Props = { slug?: string };
	let { slug }: Props = $props();

	let action = $state('');
	let workspace = $state('');
	let workspaces = $state<Workspace[]>([]);
	let items = $state<AuditEntry[]>([]);
	let cursor = $state<string | null>(null);
	let loading = $state(true);
	let more = $state(false);
	let error = $state<unknown>(null);

	const filters = $derived([
		{ value: '', label: t('settings.audit.all') },
		...(slug ? ACTION_PREFIXES : HUB_ACTION_PREFIXES).map((p) => ({
			value: p,
			label: t(`settings.audit.prefix.${p}`)
		}))
	]);
	const workspaceFilters = $derived([
		{ value: '', label: t('settings.audit.all_workspaces') },
		...workspaces.map((w) => ({ value: w.slug, label: w.name }))
	]);

	async function load(next: string | null) {
		if (next) more = true;
		else loading = true;
		error = null;
		try {
			const r = auditQuery(slug, { action, workspace }, next);
			const p = await api.get<Page<AuditEntry>>(r.path, { query: r.query });
			items = next ? [...items, ...p.items] : p.items;
			cursor = p.next_cursor;
		} catch (e) {
			error = e;
		} finally {
			loading = more = false;
		}
	}

	$effect(() => {
		void [action, workspace];
		void load(null);
	});
	$effect(() => {
		// Without the list the workspace filter offers only "All workspaces"; the log still loads.
		if (!slug)
			all<Workspace>('/workspaces').then(
				(w) => (workspaces = w),
				(e: unknown) => toast.error(errorMessage(e, 'settings'))
			);
	});
</script>

<div class="mb-4 flex items-center gap-3">
	<SelectInput
		class="w-56"
		bind:value={action}
		options={filters}
		aria-label={t('settings.audit.filter')}
	/>
	{#if !slug}
		<SelectInput
			class="w-56"
			bind:value={workspace}
			options={workspaceFilters}
			aria-label={t('settings.audit.workspace_filter')}
		/>
	{/if}
	<Button class="ml-auto" variant="ghost" disabled={loading} onclick={() => void load(null)}>
		{t('settings.audit.refresh')}
	</Button>
</div>

{#if loading}
	<Skeleton rows={6} height={44} />
{:else if error && items.length === 0}
	<ErrorState {error} scope="settings" onretry={() => void load(null)} />
{:else if items.length === 0}
	<Card.Root><EmptyState icon={ScrollText} title={t('settings.audit.empty')} /></Card.Root>
{:else}
	<AuditTable entries={items} showWorkspace={!slug} />
	{#if error}
		<ErrorState class="mt-3" {error} scope="settings" onretry={() => void load(cursor)} />
	{:else if cursor}
		<div class="mt-4 flex justify-center">
			<Button variant="outline" loading={more} onclick={() => void load(cursor)}>
				{t('settings.audit.more')}
			</Button>
		</div>
	{/if}
{/if}
