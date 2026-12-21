<script lang="ts">
	// Backup storage of all workspaces on this hub (GET /hub/backups/storage): what the restic
	// repositories use, what waits in the trash, and the disk around them. The reserve is the free
	// space the hub keeps and never gives to backups.
	import { api } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { HubBackupStorage } from '#lib/api/types/admin.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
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

{#if res.error && !res.data}
	<Card.Root>
		<Card.Header><Card.Title>{t('admin.sys.backups')}</Card.Title></Card.Header>
		<Card.Content>
			<ErrorState error={res.error} scope="settings" onretry={res.refresh} />
		</Card.Content>
	</Card.Root>
{:else if res.data}
	{@const s = res.data}
	<InfoCard
		title={t('admin.sys.backups')}
		rows={[
			{ label: t('admin.sys.backups_used'), value: formatBytes(s.used_bytes) },
			{ label: t('admin.sys.backups_trash'), value: formatBytes(s.trash_bytes) },
			{ label: t('admin.sys.disk_free'), value: formatBytes(s.free_bytes) },
			{ label: t('admin.sys.backups_total'), value: formatBytes(s.total_bytes) },
			{ label: t('admin.sys.backups_reserve'), value: formatBytes(s.reserve_bytes) },
			...hubStorageRows(s)
		]}
	/>
{/if}
