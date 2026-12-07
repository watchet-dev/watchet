<script lang="ts">
	import Server from '@lucide/svelte/icons/server';
	import type { Repo } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { ago, bytes } from './format.js';
	import { badge, overline } from './ui.js';

	type Props = { name: string; live: boolean; repo: Repo | null; onOpen: () => void };
	let { name, live, repo, onOpen }: Props = $props();

	const held = $derived(!!repo?.window?.held && !repo.large_cleanup_allowed);
	const checkBad = $derived(repo?.last_check_ok === false);
	const unconfirmed = $derived(!!repo && live && repo.password_confirmed_ms == null);
</script>

<tr class="border-t border-border-subtle bg-surface-raised/60">
	<td class="w-10 pl-5 text-text-tertiary"><Server class="size-3.5" /></td>
	<td colspan="7" class="py-2.5">
		<div class="flex flex-wrap items-center gap-x-3 gap-y-1">
			<span class="{overline} text-text-primary">{name}</span>
			{#if repo}
				<span class="{overline} font-normal text-text-tertiary">
					{t('backups.repo.summary', {
						used: bytes(repo.used_bytes),
						trash: bytes(repo.trash_bytes),
						checked: ago(repo.last_check_ms)
					})}
				</span>
			{/if}
			{#if !live}<span class="{badge.base} {badge.neutral}">{t('backups.repo.archived')}</span>{/if}
			{#if checkBad}<span class="{badge.base} {badge.danger}">
					{t('backups.repo.check_failed')}
				</span>{/if}
			{#if held}<span class="{badge.base} {badge.warning}">{t('backups.repo.held')}</span>{/if}
			{#if unconfirmed}
				<span class="{badge.base} {badge.warning}">{t('backups.repo.password_short')}</span>
			{/if}
		</div>
	</td>
	<td class="pr-5 text-right">
		{#if repo}
			<button type="button" class="{overline} text-link hover:underline" onclick={onOpen}>
				{t('backups.repo.open')}
			</button>
		{/if}
	</td>
</tr>
