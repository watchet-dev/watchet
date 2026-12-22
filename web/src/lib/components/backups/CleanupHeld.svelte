<script lang="ts">
	import Callout from '#lib/components/common/Callout.svelte';
	// "Large cleanup held" after backup_mass_delete, with Allow behind the account password (§3, S5-API-5);
	// without a held window, the same allowance as a repository action for the next window.
	import type { Repo } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { allowLargeCleanup } from './data.js';
	import Modal from '#lib/components/common/Modal.svelte';
	import PasswordForm from './PasswordForm.svelte';
	import { repoPlace } from './targets.js';
	import { Button } from '#lib/components/ui/button/index.js';

	type Props = { slug: string; repo: Repo; canWrite: boolean; onChanged: () => void };
	let { slug, repo, canWrite, onChanged }: Props = $props();

	let asking = $state(false);

	async function handleAllow(password: string, code: string) {
		await allowLargeCleanup(slug, repo.id, password, code);
		asking = false;
		onChanged();
	}
</script>

{#if repo.large_cleanup_allowed}
	<Callout tone="info">
		{t('backups.cleanup.allowed')}
	</Callout>
{:else if repo.window?.held}
	<Callout tone="warning">
		<p class="font-medium">{t('backups.repo.held')}</p>
		<p class="mt-1 text-text-secondary">{t('backups.cleanup.why')}</p>
		{#if canWrite}
			<Button variant="outline" size="sm" onclick={() => (asking = true)} class="mt-3">
				{t('backups.cleanup.allow')}
			</Button>
		{/if}
	</Callout>
{:else if canWrite && repo.archived_ms == null}
	<!-- Ahead of a held window, e.g. before lowering retention on purpose (S5-API-5 works any time). -->
	<div class="flex items-start gap-4">
		<p class="flex-1 text-[0.8125rem] text-text-secondary">{t('backups.cleanup.ahead')}</p>
		<Button variant="outline" size="sm" onclick={() => (asking = true)} class="shrink-0">
			{t('backups.cleanup.allow')}
		</Button>
	</div>
{/if}

{#if asking}
	<Modal
		bind:open={asking}
		title={t('backups.cleanup.title', { server: repo.server_name })}
		description={repoPlace(repo) === 'own_bucket'
			? t('backups.cleanup.confirm_bucket')
			: t('backups.cleanup.confirm')}
	>
		<PasswordForm
			danger
			action="backup.allow_large_cleanup"
			submitLabel={t('backups.cleanup.allow')}
			onSubmit={handleAllow}
			onCancel={() => (asking = false)}
		/>
	</Modal>
{/if}
