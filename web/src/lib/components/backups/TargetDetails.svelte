<script lang="ts">
	// The settings of the workspace's own storage in the Storage sheet (S14-UI-1, S19-UI-1). The hub blanks the address
	// and the key or the sign-in for members without backups.manage.
	import type { Target } from '#lib/api/types/backups.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatBytes } from '#lib/utils/bytes.js';
	import { serverAddress } from './serverForm.js';
	import { deletionIsFinal, versioningKey } from './targets.js';

	type Props = { target: Target };
	let { target }: Props = $props();
</script>

{#snippet row(name: string, value: string, mono = false)}
	<div class="flex items-baseline gap-4 py-1">
		<dt class="w-28 shrink-0 text-[0.8125rem] text-text-tertiary">{name}</dt>
		<dd class="min-w-0 flex-1 text-[0.8125rem] break-all {mono ? 'font-mono text-xs' : ''}">
			{value}
		</dd>
	</div>
{/snippet}

<p class="text-sm font-medium text-text-primary">
	{t(target.kind === 'sftp' ? 'backups.target.own_server' : 'backups.target.own')}
</p>
<dl class="mt-1">
	{@render row(t('backups.target.name'), target.name)}
	{#if target.kind === 'sftp'}
		{#if target.host}
			{@render row(t('backups.server.address'), serverAddress(target), true)}
			{@render row(t('backups.server.username'), target.username, true)}
			{@render row(t('backups.server.path'), target.path || '—', true)}
			{@render row(
				t('backups.server.auth'),
				t(target.auth === 'password' ? 'backups.server.auth_password' : 'backups.server.auth_key')
			)}
			{#if target.public_key}
				{@render row(t('backups.server.public_key'), target.public_key, true)}
			{/if}
			{@render row(t('backups.server.fingerprint'), target.host_fingerprint, true)}
		{/if}
		{@render row(
			t('backups.server.space'),
			target.free_bytes != null
				? t('backups.server.space_value', {
						free: formatBytes(target.free_bytes),
						total: formatBytes(target.total_bytes)
					})
				: t('backups.server.space_unknown')
		)}
	{:else}
		{#if target.endpoint}
			{@render row(t('backups.target.endpoint'), target.endpoint, true)}
			{@render row(t('backups.target.bucket'), target.bucket, true)}
			{@render row(t('backups.target.prefix'), target.prefix || '—', true)}
			{@render row(t('backups.target.region'), target.region, true)}
			{@render row(t('backups.target.path_style'), target.path_style ? '✓' : '—')}
			{@render row(t('backups.target.access_key'), target.access_key_id, true)}
		{/if}
		{@render row(
			t('backups.target.versioning'),
			t(`backups.target.versioning_${versioningKey(target.versioning)}`)
		)}
	{/if}
</dl>
{#if deletionIsFinal(target)}
	<Callout tone="warning" class="mt-2">{t('backups.target.no_versioning')}</Callout>
{/if}
