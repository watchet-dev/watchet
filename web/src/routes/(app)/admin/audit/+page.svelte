<script lang="ts">
	// Admin → Audit log (GET /audit): hub-level actions and the workspace metadata entries of every
	// workspace, on the workspace settings' audit components.
	import PageHeader from '#lib/components/common/PageHeader.svelte';
	import AuditTab from '#lib/components/settings/AuditTab.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
</script>

<div class="max-w-[90rem]">
	<PageHeader title={t('admin.audit.title')} subtitle={t('admin.audit.subtitle')} />
	<AuditTab />
</div>
