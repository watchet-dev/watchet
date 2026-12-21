<script lang="ts">
	// Admin → Backup storage (S14-UI-1): the storage changes that wait for a hub admin on top, then the
	// space backups use and the hub bucket.
	import BackupStorageCard from '#lib/components/admin/BackupStorageCard.svelte';
	import PendingTargets from '#lib/components/admin/PendingTargets.svelte';
	import PageHeader from '#lib/components/common/PageHeader.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
</script>

<div class="max-w-[75rem]">
	<PageHeader title={t('admin.storage.title')} subtitle={t('admin.storage.subtitle')} />

	<section class="mb-8">
		<h2 class="mb-3 text-base font-semibold tracking-[-0.01em]">{t('admin.sys.targets')}</h2>
		<PendingTargets />
	</section>

	<BackupStorageCard />
</div>
