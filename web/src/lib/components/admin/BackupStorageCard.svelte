<script lang="ts">
	// Backup storage of all workspaces on this hub (GET /hub/backups/storage), two cards side by side:
	// what the restic repositories use, what waits in the trash, and the disk around them (the reserve
	// is the free space the hub keeps and never gives to backups); then the hub bucket and the move of
	// repositories into it (S14-API-6, S14-UI-1).
	import { api } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { HubBackupStorage } from '#lib/api/types/admin.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import Skeleton from '#lib/components/common/Skeleton.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { formatBytes } from '#lib/utils/bytes.js';
	import { hubStorageRows } from './hubStorage.js';
	import InfoCard from './InfoCard.svelte';

	const res = poll(
		(signal) => api.get<HubBackupStorage>('/hub/backups/storage', { signal }),
		60_000
	);
	$effect(() => res.start());
</script>

{#if res.loading && !res.data}
	<Skeleton rows={4} height={48} />
{:else if res.error && !res.data}
	<ErrorState error={res.error} scope="settings" onretry={res.refresh} />
{:else if res.data}
	{@const s = res.data}
	{@const bucket = hubStorageRows(s)}
	<div class="grid grid-cols-1 gap-4 md:grid-cols-2">
		<InfoCard
			title={t('admin.storage.space')}
			rows={[
				{ label: t('admin.sys.backups_used'), value: formatBytes(s.used_bytes) },
				{ label: t('admin.sys.backups_trash'), value: formatBytes(s.trash_bytes) },
				{ label: t('admin.sys.disk_free'), value: formatBytes(s.free_bytes) },
				{ label: t('admin.sys.backups_total'), value: formatBytes(s.total_bytes) },
				{ label: t('admin.sys.backups_reserve'), value: formatBytes(s.reserve_bytes) }
			]}
		/>
		{#if bucket.length}
			<InfoCard title={t('admin.storage.hub_bucket')} rows={bucket} />
		{:else}
			<Card.Root>
				<Card.Header class="pb-2">
					<Card.Title>{t('admin.storage.hub_bucket')}</Card.Title>
				</Card.Header>
				<Card.Content class="text-[0.8125rem] text-text-secondary">
					{t('admin.storage.bucket_none')}
				</Card.Content>
			</Card.Root>
		{/if}
	</div>
{/if}
