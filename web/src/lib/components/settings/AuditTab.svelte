<script lang="ts">
	// Audit log of a workspace (route 34): newest first, 50 per page, filter by action or prefix.
	import ScrollText from '@lucide/svelte/icons/scroll-text';
	import { api, ws, type Page } from '#lib/api/http.js';
	import type { AuditEntry } from '#lib/api/types/settings.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Button from './Button.svelte';
	import Empty from './Empty.svelte';
	import ErrorCallout from './ErrorCallout.svelte';
	import NativeSelect from './NativeSelect.svelte';
	import Skeleton from './Skeleton.svelte';
	import AuditTable from './AuditTable.svelte';
	import { ACTION_PREFIXES } from './audit.js';
	import { card } from './table.js';

	type Props = { slug: string };
	let { slug }: Props = $props();

	let action = $state('');
	let items = $state<AuditEntry[]>([]);
	let cursor = $state<string | null>(null);
	let loading = $state(true);
	let more = $state(false);
	let error = $state<unknown>(null);

	const filters = $derived([
		{ value: '', label: t('settings.audit.all') },
		...ACTION_PREFIXES.map((p) => ({ value: p, label: t(`settings.audit.prefix.${p}`) }))
	]);

	async function load(next: string | null) {
		if (next) more = true;
		else loading = true;
		error = null;
		try {
			const p = await api.get<Page<AuditEntry>>(ws(slug, '/audit'), {
				query: { action: action || undefined, cursor: next, limit: 50 }
			});
			items = next ? [...items, ...p.items] : p.items;
			cursor = p.next_cursor;
		} catch (e) {
			error = e;
		} finally {
			loading = more = false;
		}
	}

	$effect(() => {
		void action;
		void load(null);
	});
</script>

<div class="mb-4 flex items-center gap-3">
	<NativeSelect
		class="w-56"
		bind:value={action}
		options={filters}
		aria-label={t('settings.audit.filter')}
	/>
	<Button class="ml-auto" variant="ghost" disabled={loading} onclick={() => void load(null)}>
		{t('settings.audit.refresh')}
	</Button>
</div>

{#if loading}
	<Skeleton rows={6} />
{:else if error && items.length === 0}
	<ErrorCallout {error} onretry={() => void load(null)} />
{:else if items.length === 0}
	<div class={card}>
		<Empty icon={ScrollText} title={t('settings.audit.empty')} />
	</div>
{:else}
	<AuditTable entries={items} />
	{#if error}
		<div class="mt-3"><ErrorCallout {error} onretry={() => void load(cursor)} /></div>
	{:else if cursor}
		<div class="mt-4 flex justify-center">
			<Button loading={more} onclick={() => void load(cursor)}>{t('settings.audit.more')}</Button>
		</div>
	{/if}
{/if}
