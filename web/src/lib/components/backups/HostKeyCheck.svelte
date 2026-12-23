<script lang="ts">
	// Reads an SFTP server's host key and lets the user compare its fingerprint before the hub trusts it (S19-TGT-2).
	// `accepted` is the key the user confirmed, empty until then and again once the address changes.
	import type { ServerKey } from '#lib/api/types/backups.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import CheckboxField from '#lib/components/common/CheckboxField.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { readHostKey } from './data.js';
	import { dialogErrors } from './probe.js';

	type Props = {
		slug: string;
		host: string;
		/** Null while the port is no number of a port. */
		port: number | null;
		/** The fingerprint the hub trusts now, when there is one. */
		previous?: string;
		accepted: string;
		error?: string;
	};
	let { slug, host, port, previous = '', accepted = $bindable(), error }: Props = $props();

	let found = $state<{ address: string; key: ServerKey } | null>(null);
	let confirmed = $state(false);
	let busy = $state(false);
	let message = $state('');

	const address = $derived(`${host.trim()} ${port}`);
	const key = $derived(found?.address === address ? found.key : null);
	const same = $derived(!!key && key.fingerprint === previous);

	$effect(() => {
		accepted = key && confirmed && !same ? key.host_key : '';
	});

	async function handleRead() {
		if (port == null) return;
		const asked = address;
		busy = true;
		message = '';
		confirmed = false;
		try {
			found = { address: asked, key: await readHostKey(slug, host.trim(), port) };
		} catch (e) {
			found = null;
			const { fields, message: text } = dialogErrors(e);
			message = text || Object.values(fields)[0] || '';
		} finally {
			busy = false;
		}
	}
</script>

{#snippet print(label: string, value: string)}
	<div>
		<dt class="text-xs text-text-tertiary">{label}</dt>
		<dd class="font-mono text-xs break-all text-text-primary">{value}</dd>
	</div>
{/snippet}

<div class="flex flex-col gap-2">
	<div class="flex flex-wrap items-center justify-between gap-2">
		<span class="text-[0.8125rem] leading-[1.125rem] font-medium text-text-secondary">
			{t('backups.server.host_key')}
		</span>
		<Button
			variant="outline"
			size="sm"
			loading={busy}
			disabled={!host.trim() || port == null}
			onclick={handleRead}
		>
			{key ? t('backups.server.read_again') : t('backups.server.read_key')}
		</Button>
	</div>
	{#if key || previous}
		<dl class="flex flex-col gap-2 rounded-lg border border-border-subtle bg-canvas px-3 py-2">
			{#if previous}{@render print(t('backups.server.key_old'), previous)}{/if}
			{#if key}
				{@render print(
					previous ? t('backups.server.key_new') : t('backups.server.fingerprint'),
					`${key.fingerprint} (${key.type})`
				)}
			{/if}
		</dl>
	{/if}
	{#if same}
		<p class="text-xs text-text-secondary">{t('backups.server.key_same')}</p>
	{:else if key}
		<CheckboxField
			bind:checked={confirmed}
			label={t('backups.server.key_confirm')}
			hint={t('backups.server.key_confirm_help')}
		/>
	{:else if !message}
		<p class="text-xs text-text-tertiary">{t('backups.server.key_help')}</p>
	{/if}
	{#if message}<Callout tone="danger">{message}</Callout>{/if}
	{#if error && !accepted}<p class="text-xs text-danger">{error}</p>{/if}
</div>
