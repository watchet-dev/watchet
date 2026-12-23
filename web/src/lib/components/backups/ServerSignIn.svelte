<script lang="ts">
	// How the hub signs in to an SFTP server (S19-UI-1): a key pair of the hub, whose public half the user installs on
	// the server, or a password.
	import CodeBlock from '#lib/components/common/CodeBlock.svelte';
	import Field from '#lib/components/common/Field.svelte';
	import Segmented from '#lib/components/common/Segmented.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import { untrack } from 'svelte';
	import { getSshKey } from './data.js';
	import type { LoginForm } from './serverForm.js';

	type Props = { slug: string; form: LoginForm; errors: Record<string, string> };
	let { slug, form = $bindable(), errors }: Props = $props();

	const id = $props.id();
	let publicKey = $state('');
	let failed = $state('');

	async function loadKey() {
		failed = '';
		try {
			publicKey = await getSshKey(slug);
		} catch (e) {
			failed = errorMessage(e, 'backups');
		}
	}

	$effect(() => {
		if (form.auth !== 'key') return;
		untrack(() => {
			if (!publicKey) void loadKey();
		});
	});
</script>

<div class="flex flex-col gap-3">
	<div class="flex flex-col items-start gap-1.5">
		<span class="text-[0.8125rem] leading-[1.125rem] font-medium text-text-secondary">
			{t('backups.server.auth')}
		</span>
		<Segmented
			label={t('backups.server.auth')}
			items={[
				{ id: 'key', label: t('backups.server.auth_key') },
				{ id: 'password', label: t('backups.server.auth_password') }
			]}
			bind:value={form.auth}
		/>
		{#if errors.auth}<p class="text-xs text-danger">{errors.auth}</p>{/if}
	</div>
	{#if form.auth === 'password'}
		<Field id="{id}-password" label={t('backups.server.password')} error={errors.password}>
			<Input
				id="{id}-password"
				type="password"
				bind:value={form.password}
				autocomplete="new-password"
				aria-invalid={!!errors.password}
			/>
		</Field>
	{:else if failed}
		<div class="flex items-center gap-3">
			<p class="text-xs text-danger">{failed}</p>
			<Button variant="outline" size="sm" onclick={loadKey}>{t('common.retry')}</Button>
		</div>
	{:else if publicKey}
		<div>
			<p class="mb-1.5 text-xs text-text-tertiary">{t('backups.server.public_key_help')}</p>
			<CodeBlock code={publicKey} />
		</div>
	{/if}
</div>
