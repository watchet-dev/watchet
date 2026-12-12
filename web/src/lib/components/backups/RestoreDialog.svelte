<script lang="ts">
	// §8 Restore: password → a 1 h read token → commands for bash/zsh or PowerShell.
	import Callout from '#lib/components/common/Callout.svelte';
	import Tabs from '#lib/components/common/Tabs.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import type { ReadToken, Snapshot } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import CodeBlock from '#lib/components/common/CodeBlock.svelte';
	import { issueReadToken } from './data.js';
	import { when } from './format.js';
	import { formatDateTime } from '#lib/utils/time.js';
	import Modal from '#lib/components/common/Modal.svelte';
	import PasswordForm from './PasswordForm.svelte';
	import { RESTIC_INSTALL, dbCommand, dbKind, fetchCommands, type Shell } from './restore.js';

	type Props = { slug: string; snapshot: Snapshot; onClose: () => void };
	let { slug, snapshot, onClose }: Props = $props();

	let open = $state(true);
	let token = $state<ReadToken | null>(null);
	let shell = $state<Shell>('bash');

	$effect(() => {
		if (!open) onClose();
	});

	const kind = $derived(dbKind(snapshot.file_name));
	const title = $derived(
		t('backups.restore.title', { name: snapshot.source_name, time: when(snapshot.time_ms) })
	);

	async function handleToken(password: string) {
		token = await issueReadToken(slug, snapshot.repo_id, password);
	}
	const SHELLS = ['bash', 'powershell'] as const;
</script>

<Modal
	bind:open
	{title}
	size={token ? 'xl' : 'md'}
	description={token ? undefined : t('backups.restore.intro')}
>
	{#if !token}
		<PasswordForm
			submitLabel={t('backups.restore.get')}
			onSubmit={handleToken}
			onCancel={() => (open = false)}
		/>
	{:else}
		<Callout tone="warning" class="mb-4">
			{t('backups.restore.once')}
			{t('backups.restore.expires', { time: formatDateTime(token.expires_ms) })}
		</Callout>
		<div class="mb-3 flex items-end gap-4">
			<Tabs
				tabs={SHELLS.map((s) => ({ id: s, label: t(`backups.restore.shell.${s}`) }))}
				bind:active={
					() => shell, (v: string) => (shell = v === 'powershell' ? 'powershell' : 'bash')
				}
				class="flex-1"
			/>
			<Button
				variant="link"
				href={RESTIC_INSTALL}
				target="_blank"
				rel="noopener noreferrer"
				class="mb-2"
			>
				{t('backups.restore.install')}
			</Button>
		</div>
		<p class="mb-2 text-[0.8125rem] text-text-secondary">{t('backups.restore.step_fetch')}</p>
		<CodeBlock code={fetchCommands(shell, token, snapshot)} />
		{#if kind}
			<p class="mt-4 mb-2 text-[0.8125rem] text-text-secondary">
				{t(`backups.restore.step_${kind}`)}
			</p>
			<CodeBlock code={dbCommand(shell, kind, snapshot.file_name)} />
		{/if}
		<p class="mt-4 text-[0.8125rem] text-text-tertiary">{t('backups.restore.no_password')}</p>
	{/if}
</Modal>
