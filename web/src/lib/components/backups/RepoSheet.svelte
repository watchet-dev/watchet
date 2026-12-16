<script lang="ts">
	import Callout from '#lib/components/common/Callout.svelte';
	// The server's repository card of §8 as a sheet: facts, password status, held cleanup,
	// Run maintenance now, and its snapshots (also of archived repositories) with Restore.
	import type { Repo } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import CleanupHeld from './CleanupHeld.svelte';
	import MaintenanceFailure from './MaintenanceFailure.svelte';
	import CodeBlock from '#lib/components/common/CodeBlock.svelte';
	import { maintain, repoSnapshotsPath } from './data.js';
	import { requestId } from './format.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import Sheet from '#lib/components/common/Sheet.svelte';
	import RepoFacts from './RepoFacts.svelte';
	import SnapshotList from './SnapshotList.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { overline } from '#lib/components/common/styles.js';
	import { auth } from '#lib/stores/auth.svelte.js';

	type Props = {
		slug: string;
		repo: Repo;
		limitBytes: number;
		canWrite: boolean;
		onClose: () => void;
		onChanged: () => void;
	};
	let { slug, repo, limitBytes, canWrite, onClose, onChanged }: Props = $props();
	const canRestore = $derived(auth.can(slug, 'backups.restore'));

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
			notice = { text: errorMessage(e, 'backups'), ok: false };
		} finally {
			busy = false;
		}
	}
</script>

<Sheet bind:open title={t('backups.repo.title', { server: repo.server_name })}>
	<div class="space-y-5">
		<RepoFacts {repo} {limitBytes} />

		{#if repo.server_live && repo.password_confirmed_ms == null}
			<Callout tone="warning">
				<p class="mb-2 text-text-primary">{t('backups.repo.password_unconfirmed')}</p>
				<CodeBlock code="sudo watchet-agent backup password --confirm" />
			</Callout>
		{/if}

		<MaintenanceFailure {slug} {repo} {canWrite} {onChanged} />

		<CleanupHeld {slug} {repo} {canWrite} {onChanged} />

		{#if canWrite && repo.server_live}
			<div class="flex items-center gap-3">
				<Button
					variant="outline"
					disabled={busy || repo.maintenance_active}
					onclick={handleMaintain}
				>
					{repo.maintenance_active
						? t('backups.repo.maintenance_running')
						: t('backups.repo.maintain')}
				</Button>
				{#if notice}
					<span
						class="text-[0.8125rem] {notice.ok ? 'text-text-secondary' : 'text-danger'}"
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
				<SnapshotList {slug} path={repoSnapshotsPath(slug, repo.id)} {canRestore} showSource />
			</div>
		</section>
	</div>
</Sheet>
