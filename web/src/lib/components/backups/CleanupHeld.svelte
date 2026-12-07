<script lang="ts">
	// "Large cleanup held" after backup_mass_delete, with Allow behind the account password (§3, S5-API-5).
	import type { Repo } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { allowLargeCleanup } from './data.js';
	import Modal from './Modal.svelte';
	import PasswordForm from './PasswordForm.svelte';
	import { btn } from './ui.js';

	type Props = { slug: string; repo: Repo; canWrite: boolean; onChanged: () => void };
	let { slug, repo, canWrite, onChanged }: Props = $props();

	let asking = $state(false);

	async function handleAllow(password: string) {
		await allowLargeCleanup(slug, repo.id, password);
		asking = false;
		onChanged();
	}
</script>

{#if repo.large_cleanup_allowed}
	<div
		class="rounded-lg border border-info-edge bg-info-tint px-4 py-3 text-[13px] text-text-primary"
	>
		{t('backups.cleanup.allowed')}
	</div>
{:else if repo.window?.held}
	<div
		class="rounded-lg border border-warning-edge bg-warning-tint px-4 py-3 text-[13px] text-text-primary"
	>
		<p class="font-medium">{t('backups.repo.held')}</p>
		<p class="mt-1 text-text-secondary">{t('backups.cleanup.why')}</p>
		{#if canWrite}
			<button type="button" class="{btn.secondary} {btn.sm} mt-3" onclick={() => (asking = true)}>
				{t('backups.cleanup.allow')}
			</button>
		{/if}
	</div>
{/if}

{#if asking}
	<Modal
		bind:open={asking}
		title={t('backups.cleanup.title', { server: repo.server_name })}
		description={t('backups.cleanup.confirm')}
	>
		<PasswordForm
			danger
			submitLabel={t('backups.cleanup.allow')}
			onSubmit={handleAllow}
			onCancel={() => (asking = false)}
		/>
	</Modal>
{/if}
