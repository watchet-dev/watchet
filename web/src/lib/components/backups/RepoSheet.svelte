<script lang="ts">
	// The server's repository card of §8 as a sheet: facts, password status, held cleanup,
	// Run maintenance now, and its snapshots (also of archived repositories) with Restore.
	import type { Repo } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import CleanupHeld from './CleanupHeld.svelte';
	import CodeBlock from './CodeBlock.svelte';
	import { maintain, repoSnapshotsPath } from './data.js';
	import { errorText, requestId } from './format.js';
	import Modal from './Modal.svelte';
	import RepoFacts from './RepoFacts.svelte';
	import SnapshotList from './SnapshotList.svelte';
	import { btn, overline } from './ui.js';

	type Props = {
		slug: string;
		repo: Repo;
		limitBytes: number;
		canWrite: boolean;
		onClose: () => void;
		onChanged: () => void;
	};
	let { slug, repo, limitBytes, canWrite, onClose, onChanged }: Props = $props();

	let open = $state(true);
	let busy = $state(false);
	let notice = $state<{ text: string; ok: boolean } | null>(null);
	let key = '';

	$effect(() => {
		if (!open) onClose();
	});

	async function handleMaintain() {
		busy = true;
		key ||= requestId();
		try {
			await maintain(slug, repo.id, key);
			key = '';
			notice = { text: t('backups.repo.maintenance_started'), ok: true };
			onChanged();
		} catch (e) {
			notice = { text: errorText(e), ok: false };
		} finally {
			busy = false;
		}
	}
</script>

<Modal bind:open sheet title={t('backups.repo.title', { server: repo.server_name })}>
	<div class="space-y-5">
		<RepoFacts {repo} {limitBytes} />

		{#if repo.server_live && repo.password_confirmed_ms == null}
			<div class="rounded-lg border border-warning-edge bg-warning-tint px-4 py-3 text-[13px]">
				<p class="mb-2 text-text-primary">{t('backups.repo.password_unconfirmed')}</p>
				<CodeBlock code="sudo watchet-agent backup password --confirm" />
			</div>
		{/if}

		<CleanupHeld {slug} {repo} {canWrite} {onChanged} />

		{#if canWrite && repo.server_live}
			<div class="flex items-center gap-3">
				<button
					type="button"
					class={btn.secondary}
					disabled={busy || repo.maintenance_active}
					onclick={handleMaintain}
				>
					{repo.maintenance_active
						? t('backups.repo.maintenance_running')
						: t('backups.repo.maintain')}
				</button>
				{#if notice}
					<span
						class="text-[13px] {notice.ok ? 'text-text-secondary' : 'text-danger'}"
						role="status"
					>
						{notice.text}
					</span>
				{/if}
			</div>
		{/if}

		<section>
			<h3 class="{overline} mb-2 text-text-tertiary">{t('backups.tab.snapshots')}</h3>
			<div class="-mx-5 border-t border-border-subtle">
				<SnapshotList
					{slug}
					path={repoSnapshotsPath(slug, repo.id)}
					canRestore={canWrite}
					showSource
				/>
			</div>
		</section>
	</div>
</Modal>
