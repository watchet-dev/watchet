<script lang="ts">
	// The failed last maintenance of a repository: the agent's error and log tail (S5-MAI-6), and closing its
	// maintenance and check alerts by hand behind the account password (S5-API-12), for a server whose next
	// maintenance would only come next week or never.
	import type { Repo } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import Modal from '#lib/components/common/Modal.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { resolveMaintenanceAlerts } from './data.js';
	import PasswordForm from './PasswordForm.svelte';

	type Props = { slug: string; repo: Repo; canWrite: boolean; onChanged: () => void };
	let { slug, repo, canWrite, onChanged }: Props = $props();

	let asking = $state(false);
	const failed = $derived(repo.last_maintenance_ok === false && !repo.maintenance_active);

	async function handleResolve(password: string) {
		await resolveMaintenanceAlerts(slug, repo.id, password);
		asking = false;
		onChanged();
	}
</script>

{#if failed || repo.maintenance_alerts_open}
	<Callout tone="warning">
		<p class="font-medium text-text-primary">{t('backups.repo.maintenance_failed')}</p>
		{#if failed && repo.last_maintenance_error}
			<p class="mt-1 text-text-secondary">{repo.last_maintenance_error}</p>
		{/if}
		{#if failed && repo.last_maintenance_log}
			<pre
				class="mt-2 max-h-48 overflow-auto rounded-md border border-border-subtle bg-canvas p-2 font-mono text-xs leading-5 whitespace-pre-wrap text-text-secondary">{repo.last_maintenance_log}</pre>
		{/if}
		{#if canWrite && repo.maintenance_alerts_open}
			<p class="mt-2 text-text-secondary">{t('backups.repo.resolve_why')}</p>
			<Button variant="outline" size="sm" onclick={() => (asking = true)} class="mt-3">
				{t('backups.repo.resolve')}
			</Button>
		{/if}
	</Callout>
{/if}

{#if asking}
	<Modal
		bind:open={asking}
		title={t('backups.repo.resolve_title', { server: repo.server_name })}
		description={t('backups.repo.resolve_confirm')}
	>
		<PasswordForm
			submitLabel={t('backups.repo.resolve')}
			onSubmit={handleResolve}
			onCancel={() => (asking = false)}
		/>
	</Modal>
{/if}
