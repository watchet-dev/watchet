<script lang="ts">
	// §8 Restore: password → a 1 h read token → commands for bash/zsh or PowerShell.
	import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
	import type { ReadToken, Snapshot } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import CodeBlock from './CodeBlock.svelte';
	import { issueReadToken } from './data.js';
	import { fullTime, when } from './format.js';
	import Modal from './Modal.svelte';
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
</script>

<Modal
	bind:open
	{title}
	wide={!!token}
	description={token ? undefined : t('backups.restore.intro')}
>
	{#if !token}
		<PasswordForm
			submitLabel={t('backups.restore.get')}
			onSubmit={handleToken}
			onCancel={() => (open = false)}
		/>
	{:else}
		<div
			class="mb-4 flex gap-2.5 rounded-lg border border-warning-edge bg-warning-tint px-4 py-3 text-[13px] text-text-primary"
		>
			<TriangleAlert class="mt-0.5 size-4 shrink-0 text-warning" />
			<div>
				{t('backups.restore.once')}
				{t('backups.restore.expires', { time: fullTime(token.expires_ms) })}
			</div>
		</div>
		<div class="mb-3 flex items-center gap-1 border-b border-border-subtle" role="tablist">
			{#each ['bash', 'powershell'] as const as s (s)}
				<button
					type="button"
					role="tab"
					aria-selected={shell === s}
					class="-mb-px border-b-2 px-3 py-2 text-[13px] font-medium {shell === s
						? 'border-text-primary text-text-primary'
						: 'border-transparent text-text-tertiary hover:text-text-primary'}"
					onclick={() => (shell = s)}
				>
					{t(`backups.restore.shell.${s}`)}
				</button>
			{/each}
			<a
				class="ml-auto text-[13px] text-link hover:underline"
				href={RESTIC_INSTALL}
				target="_blank"
				rel="noopener noreferrer"
			>
				{t('backups.restore.install')}
			</a>
		</div>
		<p class="mb-2 text-[13px] text-text-secondary">{t('backups.restore.step_fetch')}</p>
		<CodeBlock code={fetchCommands(shell, token, snapshot)} />
		{#if kind}
			<p class="mt-4 mb-2 text-[13px] text-text-secondary">{t(`backups.restore.step_${kind}`)}</p>
			<CodeBlock code={dbCommand(shell, kind, snapshot.file_name)} />
		{/if}
		<p class="mt-4 text-[13px] text-text-tertiary">{t('backups.restore.no_password')}</p>
	{/if}
</Modal>
