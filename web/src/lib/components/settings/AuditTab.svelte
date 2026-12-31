<script lang="ts">
	// Audit log of a workspace (route 34), or the hub-wide log without `slug` (admins: hub actions and
	// workspace metadata, filterable by workspace): newest first, 50 per page, filter by action prefix.
	import ScrollText from '@lucide/svelte/icons/scroll-text';
	import { all } from '#lib/api/http.js';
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
	import { Paged } from '#lib/components/backups/paged.svelte.js';
	import AuditTable from './AuditTable.svelte';
	import { ACTION_PREFIXES, HUB_ACTION_PREFIXES, auditPath } from './audit.js';

	type Props = { slug?: string };
	let { slug }: Props = $props();

	let action = $state('');
	let workspace = $state('');
	let workspaces = $state<Workspace[]>([]);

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

	const list = new Paged<AuditEntry>(() => auditPath(slug, { action, workspace }));
	$effect(() => {
		void [slug, action, workspace];
		void list.restart();
		return list.stop;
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
	<Button
		class="ml-auto"
		variant="ghost"
		disabled={list.loading}
		onclick={() => void list.reload()}
	>
		{t('settings.audit.refresh')}
	</Button>
</div>

{#if list.error && list.items.length === 0}
	<ErrorState error={list.error} scope="settings" onretry={() => void list.retry()} />
{:else if list.loading && list.items.length === 0}
	<Skeleton rows={6} height={44} />
{:else if list.items.length === 0}
	<Card.Root><EmptyState icon={ScrollText} title={t('settings.audit.empty')} /></Card.Root>
{:else}
	<div class={{ 'opacity-60': list.stale }} aria-busy={list.stale}>
		<AuditTable entries={list.items} showWorkspace={!slug} />
	</div>
	{#if list.error}
		<ErrorState
			class="mt-3"
			error={list.error}
			scope="settings"
			onretry={() => void list.retry()}
		/>
	{:else if list.more}
		<div class="mt-4 flex justify-center">
			<Button variant="outline" loading={list.loading} onclick={list.loadMore}>
				{t('settings.audit.more')}
			</Button>
		</div>
	{/if}
{/if}
