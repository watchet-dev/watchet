<script lang="ts">
	// §8 Restore: an optional "as of" time and the password → a 1 h read token → commands for
	// bash/zsh or PowerShell.
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/http.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import AsOfField from './AsOfField.svelte';
	import Tabs from '#lib/components/common/Tabs.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import type { ReadToken, Snapshot } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import CodeBlock from '#lib/components/common/CodeBlock.svelte';
	import { changed } from '#lib/components/common/unsaved.js';
	import { issueReadToken } from './data.js';
	import { when } from './format.js';
	import {
		formatDateTime,
		formatStamp,
		fromLocalInput,
		isHalfTyped,
		toLocalInput
	} from '#lib/utils/time.js';
	import Modal from '#lib/components/common/Modal.svelte';
	import PasswordForm from './PasswordForm.svelte';
	import {
		RESTIC_INSTALL,
		dbCommand,
		dbKind,
		defaultAsOf,
		fetchCommands,
		type Shell
	} from './restore.js';

	type Props = { slug: string; snapshot: Snapshot; onClose: () => void };
	let { slug, snapshot, onClose }: Props = $props();

	let open = $state(true);
	let token = $state<ReadToken | null>(null);
	let shell = $state<Shell>('bash');
	const start = untrack(() => defaultAsOf(snapshot));
	const initialAsOf = start == null ? '' : toLocalInput(start);
	let asOf = $state(initialAsOf);
	let asOfError = $state('');
	let asOfInput = $state<HTMLInputElement | null>(null);
	/** The token is on its way; it is shown only once. */
	let issuing = $state(false);

	$effect(() => {
		if (!open) onClose();
	});

	// The password and the code are cheap to retype; only a changed time counts as unsaved input.
	const dirty = $derived(!token && changed(initialAsOf, asOf));
	const kind = $derived(dbKind(snapshot.file_name));
	const title = $derived(
		t('backups.restore.title', { name: snapshot.source_name, time: when(snapshot.time_ms) })
	);

	async function handleToken(password: string, code: string) {
		const at = fromLocalInput(asOf, start);
		// Without this a half-typed time would read as none, and the token as "the repository as it is now".
		if (isHalfTyped(asOfInput, asOf)) asOfError = t('common.date_incomplete');
		else if (at == null && !snapshot.present) asOfError = t('backups.restore.as_of_required');
		else if (at != null && at > Date.now()) asOfError = t('backups.restore.as_of_future');
		else asOfError = '';
		if (asOfError) return;
		try {
			token = await issueReadToken(slug, snapshot.repo_id, password, at, code);
		} catch (e) {
			// The hub answers 400 for a time older than its trash keeps (S5-API-6) and does not say
			// how long that is, so the text names the default.
			if (!(at != null && e instanceof ApiError && e.code === 'bad_request')) throw e;
			asOfError = t('backups.restore.as_of_range');
		}
	}
	const SHELLS = ['bash', 'powershell'] as const;
</script>

<Modal
	bind:open
	{title}
	size={token ? 'xl' : 'md'}
	{dirty}
	busy={issuing}
	held={!!token}
	description={token ? undefined : t('backups.restore.intro')}
>
	{#snippet children(close)}
		{#if !token}
			<AsOfField
				bind:value={asOf}
				bind:input={asOfInput}
				required={!snapshot.present}
				error={asOfError}
			/>
			<PasswordForm
				bind:busy={issuing}
				action="backup.read_access"
				submitLabel={t('backups.restore.get')}
				onSubmit={handleToken}
				onCancel={close}
			/>
		{:else}
			<Callout tone="warning" class="mb-4">
				{t('backups.restore.once')}
				{t('backups.restore.expires', { time: formatDateTime(token.expires_ms) })}
			</Callout>
			{#if token.as_of_ms != null}
				<Callout tone="info" class="mb-4">
					{t('backups.restore.as_of_issued', { time: formatStamp(token.as_of_ms) })}
				</Callout>
			{/if}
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
			<div class="mt-5 flex justify-end">
				<Button onclick={() => (open = false)}>{t('common.done')}</Button>
			</div>
		{/if}
	{/snippet}
</Modal>
