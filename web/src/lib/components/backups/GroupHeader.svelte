<script lang="ts">
	import { Button } from '#lib/components/ui/button/index.js';
	import Server from '@lucide/svelte/icons/server';
	import type { Repo } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { ago } from './format.js';
	import { repoPlace } from './targets.js';
	import { formatBytes } from '#lib/utils/bytes.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { overline } from '#lib/components/common/styles.js';
	import * as Table from '#lib/components/ui/table/index.js';

	type Props = { name: string; live: boolean; repo: Repo | null; onOpen: () => void };
	let { name, live, repo, onOpen }: Props = $props();

	const held = $derived(!!repo?.window?.held && !repo.large_cleanup_allowed);
	const checkBad = $derived(repo?.last_check_ok === false);
	const unconfirmed = $derived(!!repo && live && repo.password_confirmed_ms == null);
</script>

<Table.Row class="bg-surface-raised/60">
	<Table.Cell class="w-10"><Server class="size-3.5" /></Table.Cell>
	<Table.Cell colspan={7}>
		<div class="flex flex-wrap items-center gap-x-3 gap-y-1">
			<span class="{overline} text-text-primary">{name}</span>
			{#if repo}
				<span class="{overline} font-normal text-text-tertiary">
					{t('backups.repo.summary', {
						used: formatBytes(repo.used_bytes),
						trash: formatBytes(repo.trash_bytes),
						checked: ago(repo.last_check_ms)
					})}
				</span>
			{/if}
			{#if repo?.frozen}
				<Badge variant="neutral">{t('backups.repo.frozen')}</Badge>
			{:else if !live}
				<Badge variant="neutral">{t('backups.repo.archived')}</Badge>
			{/if}
			{#if repo}
				<Badge variant="neutral">{t(`backups.repo.place.${repoPlace(repo)}`)}</Badge>
			{/if}
			{#if repo?.moving}<Badge variant="warning">{t('backups.repo.moving')}</Badge>{/if}
			{#if checkBad}<Badge variant="danger">
					{t('backups.repo.check_failed')}
				</Badge>{/if}
			{#if held}<Badge variant="warning">{t('backups.repo.held')}</Badge>{/if}
			{#if unconfirmed}
				<Badge variant="warning">{t('backups.repo.password_short')}</Badge>
			{/if}
		</div>
	</Table.Cell>
	<Table.Cell class="text-right">
		{#if repo}
			<Button variant="link" class={overline} onclick={onOpen}>
				{t('backups.repo.open')}
			</Button>
		{/if}
	</Table.Cell>
</Table.Row>
